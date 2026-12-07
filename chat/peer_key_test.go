package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestGeneratePeerKeyNoOverwrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "peer.key")
	id, err := generatePeerKey(path)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(raw, []byte(peerKeyMagic)) {
		t.Fatal("missing DPAPI format")
	}

	clear, err := readPeerKey(path, false)
	if err != nil {
		t.Fatal(err)
	}

	if bytes.Contains(raw, clear) {
		t.Fatal("plaintext peer key on disk")
	}

	key, err := crypto.UnmarshalPrivateKey(clear)
	wipePeerBytes(clear)
	if err != nil {
		t.Fatal(err)
	}
	derived, err := peer.IDFromPrivateKey(key)
	if err != nil || derived != id {
		t.Fatal("generated key identity mismatch")
	}
	if _, err = generatePeerKey(path); !errors.Is(err, os.ErrExist) {
		t.Fatal("existing key not rejected")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(raw, after) {
		t.Fatal("existing key changed")
	}
	second, err := generatePeerKey(filepath.Join(dir, "second.key"))
	if err != nil || second == id {
		t.Fatal("new key identity not unique")
	}
	if _, err = generatePeerKey("relative.key"); err == nil {
		t.Fatal("relative path accepted")
	}
	if _, err = generatePeerKey(filepath.Join(dir, "missing", "peer.key")); err == nil {
		t.Fatal("missing parent accepted")
	}
	t.Log("New peer key verified; existing key unchanged; relative path and missing parent rejected")
}
