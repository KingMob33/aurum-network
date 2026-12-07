package main

import (
	"bytes"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestPeerKeyDPAPIMigration(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, "legacy.key")
	dst := filepath.Join(dir, "peer.dpapi")

	key, _, err := crypto.GenerateEd25519Key(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	id, err := peer.IDFromPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}

	raw, err := crypto.MarshalPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	defer wipePeerBytes(raw)

	if err = os.WriteFile(old, raw, 0600); err != nil {
		t.Fatal(err)
	}

	if _, err = readPeerKey(old, false); err == nil {
		t.Fatal("unencrypted key accepted in normal mode")
	}

	legacy, err := readPeerKey(old, true)
	if err != nil {
		t.Fatal(err)
	}

	imported, err := crypto.UnmarshalPrivateKey(legacy)
	wipePeerBytes(legacy)
	if err != nil {
		t.Fatal(err)
	}

	if err = writeProtectedPeerKey(dst, imported); err != nil {
		t.Fatal(err)
	}

	clear, err := readPeerKey(dst, false)
	if err != nil {
		t.Fatal(err)
	}

	restored, err := crypto.UnmarshalPrivateKey(clear)
	wipePeerBytes(clear)
	if err != nil {
		t.Fatal(err)
	}

	derived, err := peer.IDFromPrivateKey(restored)
	if err != nil || derived != id {
		t.Fatal("Peer ID changed")
	}

	unchanged, err := os.ReadFile(old)
	if err != nil || !bytes.Equal(raw, unchanged) {
		t.Fatal("original key modified")
	}
	wipePeerBytes(unchanged)

	if err = writeProtectedPeerKey(dst, imported); err == nil {
		t.Fatal("existing encrypted key overwritten")
	}

	if _, err = readPeerKey(dst, true); err == nil {
		t.Fatal("protected key accepted as legacy")
	}

	if err = os.WriteFile(dst,
		[]byte(peerKeyMagic+"invalid"), 0600); err != nil {
		t.Fatal(err)
	}

	if _, err = readPeerKey(dst, false); err == nil {
		t.Fatal("corrupted DPAPI key accepted")
	}

	t.Log("DPAPI migration verified; Peer ID unchanged")
}
