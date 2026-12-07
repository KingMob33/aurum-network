package engine

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

const chatHistoryLimit = 200
const chatHistoryMax = 4 << 20
const chatHistoryMagic = "AURUM-ANDROID-H1\x00"

var historyFailure atomic.Bool

func HistoryFailed() bool { return historyFailure.Load() }

type Message struct {
	Direction string `json:"direction"`
	Text      string `json:"text"`
	Time      string `json:"time"`
}

type chatHistory struct {
	dir, scope string
	aead       cipher.AEAD
}

func newChatHistory(dir, scope, encoded string) (*chatHistory, error) {
	key, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(key) != 32 {
		return nil, errors.New("invalid history key")
	}
	defer func() {
		for i := range key {
			key[i] = 0
		}
	}()
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return &chatHistory{dir, scope, aead}, nil
}
func (h *chatHistory) path(contact string) string {
	sum := sha256.Sum256([]byte(contact))
	return filepath.Join(h.dir, hex.EncodeToString(sum[:])+".aeh")
}
func (h *chatHistory) aad(contact string) []byte {
	return []byte(chatHistoryMagic + h.scope + "\x00" + contact)
}
func validChatMessages(m []Message) bool {
	if len(m) > chatHistoryLimit {
		return false
	}
	for _, v := range m {
		if (v.Direction != "in" && v.Direction != "out") || len(v.Text) > 2000 || strings.TrimSpace(v.Text) == "" {
			return false
		}
		if _, err := time.Parse(time.RFC3339Nano, v.Time); err != nil {
			return false
		}
	}
	return true
}
func (h *chatHistory) load(contact string) ([]Message, error) {
	f, e := os.Open(h.path(contact))
	if errors.Is(e, os.ErrNotExist) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, chatHistoryMax+1))
	if e != nil {
		return nil, e
	}
	n := h.aead.NonceSize()
	off := len(chatHistoryMagic)
	if len(raw) > chatHistoryMax || len(raw) < off+n+h.aead.Overhead() || string(raw[:off]) != chatHistoryMagic {
		return nil, errors.New("history invalid")
	}
	plain, e := h.aead.Open(nil, raw[off:off+n], raw[off+n:], h.aad(contact))
	if e != nil {
		return nil, e
	}
	var m []Message
	if e = json.Unmarshal(plain, &m); e != nil || !validChatMessages(m) {
		return nil, errors.New("history messages invalid")
	}
	return m, nil
}
func (h *chatHistory) save(contact string, m []Message) error {
	if !validChatMessages(m) {
		return errors.New("invalid messages")
	}
	plain, e := json.Marshal(m)
	if e != nil {
		return e
	}
	nonce := make([]byte, h.aead.NonceSize())
	if _, e = rand.Read(nonce); e != nil {
		return e
	}
	raw := append([]byte(chatHistoryMagic), nonce...)
	raw = h.aead.Seal(raw, nonce, plain, h.aad(contact))
	if len(raw) > chatHistoryMax {
		return errors.New("history too large")
	}
	f, e := os.CreateTemp(h.dir, ".history-tmp-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if _, e = f.Write(raw); e != nil {
		return e
	}
	if e = f.Sync(); e != nil {
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	if e = os.Rename(f.Name(), h.path(contact)); e != nil {
		return e
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	d, e := os.Open(h.dir)
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}
