package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const historyLimit = 200
const historyMaxFile = 4 << 20
const historyMagic = "AURUMH1\x00"

type Message struct {
	Direction string `json:"direction"`
	Text      string `json:"text"`
	Time      string `json:"time"`
}

type History struct {
	dir, scope string
	aead       cipher.AEAD
	replace    func(string, string) error
}

func digest(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func boundedRead(path string, max int64) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, max+1))
	if e != nil {
		return nil, e
	}
	if int64(len(b)) > max {
		return nil, errors.New("history file exceeds limit")
	}
	return b, nil
}
func atomicHistoryWrite(path string, b []byte, replace func(string, string) error) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".history-tmp-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, e = f.Write(b); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return replace(f.Name(), path)
}

// Caller holds an exclusive OS-level lock for the lifetime of this store.
func openHistory(dir, scope string, protect, unprotect func([]byte) ([]byte, error), replace func(string, string) error) (*History, error) {
	p := filepath.Join(dir, "key.dpapi")
	blob, e := boundedRead(p, 65536)
	var key []byte
	if errors.Is(e, os.ErrNotExist) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.Name() != "history.lock" {
				return nil, errors.New("missing history key in nonempty store; restore backup, do not reset")
			}
		}
		key = make([]byte, 32)
		if _, e = rand.Read(key); e != nil {
			return nil, e
		}
		blob, e = protect(key)
		if e != nil {
			return nil, e
		}
		if e = atomicHistoryWrite(p, blob, replace); e != nil {
			return nil, e
		}
	} else if e != nil {
		return nil, e
	} else {
		key, e = unprotect(blob)
		if e != nil {
			return nil, e
		}
	}
	defer func() {
		for i := range key {
			key[i] = 0
		}
	}()
	if len(key) != 32 {
		return nil, errors.New("invalid history key")
	}
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	aead, e := cipher.NewGCM(block)
	if e != nil {
		return nil, e
	}
	return &History{dir, scope, aead, replace}, nil
}
func (h *History) path(wallet string) string { return filepath.Join(h.dir, digest(wallet)+".aeh") }
func (h *History) aad(wallet string) []byte  { return []byte(historyMagic + h.scope + "\x00" + wallet) }
func (h *History) load(wallet string) ([]Message, error) {
	raw, e := boundedRead(h.path(wallet), historyMaxFile)
	if errors.Is(e, os.ErrNotExist) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	n := h.aead.NonceSize()
	if len(raw) < len(historyMagic)+n+h.aead.Overhead() || string(raw[:len(historyMagic)]) != historyMagic {
		return nil, errors.New("invalid encrypted history format")
	}
	body := raw[len(historyMagic):]
	plain, e := h.aead.Open(nil, body[:n], body[n:], h.aad(wallet))
	if e != nil {
		return nil, errors.New("history authentication failed; original retained")
	}
	var msgs []Message
	if e = json.Unmarshal(plain, &msgs); e != nil {
		return nil, e
	}
	if len(msgs) > historyLimit {
		return nil, errors.New("history exceeds message limit")
	}
	for _, m := range msgs {
		if (m.Direction != "in" && m.Direction != "out") || len(m.Text) > 2000 || len(m.Time) > 64 {
			return nil, errors.New("invalid history record")
		}
	}
	return msgs, nil
}
func (h *History) save(wallet string, msgs []Message) error {
	if len(msgs) > historyLimit {
		return errors.New("history exceeds message limit")
	}
	plain, e := json.Marshal(msgs)
	if e != nil {
		return e
	}
	nonce := make([]byte, h.aead.NonceSize())
	if _, e = rand.Read(nonce); e != nil {
		return e
	}
	raw := append([]byte(historyMagic), nonce...)
	raw = h.aead.Seal(raw, nonce, plain, h.aad(wallet))
	if len(raw) > historyMaxFile {
		return fmt.Errorf("history exceeds file limit")
	}
	return atomicHistoryWrite(h.path(wallet), raw, h.replace)
}
