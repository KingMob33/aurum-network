package engine

import (
	"crypto/cipher"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
)

const historyLimit = chatHistoryLimit
const historyMaxFile = chatHistoryMax

type History struct {
	dir, scope string
	aead       cipher.AEAD
	replace    func(string, string) error
}

func receiptStorage(h *chatHistory) *History {
	return &History{h.dir, h.scope, h.aead, replaceReceiptFile}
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
