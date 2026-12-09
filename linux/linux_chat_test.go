package main

import (
	"bytes"
	"path/filepath"
	"testing"

	engine "aurum.local/chat-p2p"
)

func TestLinuxChatHistoryKey(t *testing.T) {

	secret, err := engine.NewMnemonic()

	if err != nil {
		t.Fatal(err)
	}

	address, err := engine.WalletAddress(secret)

	if err != nil {
		t.Fatal(err)
	}

	root := filepath.Join(t.TempDir(), "chat")

	if err := ensureVaultDir(root); err != nil {
		t.Fatal(err)
	}

	salt, err := chatHistorySalt(root)

	if err != nil {
		t.Fatal(err)
	}

	again, err := chatHistorySalt(root)

	if err != nil || !bytes.Equal(salt, again) {
		t.Fatal("Salt persistence failed")
	}

	k1, err := deriveChatHistoryKey(
		[]byte(secret), salt, address,
	)

	if err != nil {
		t.Fatal(err)
	}

	defer clear(k1)

	k2, err := deriveChatHistoryKey(
		[]byte(secret), again, address,
	)

	if err != nil || !bytes.Equal(k1, k2) {
		t.Fatal("History key recovery failed")
	}

	defer clear(k2)

	salt[0] ^= 1

	k3, err := deriveChatHistoryKey(
		[]byte(secret), salt, address,
	)

	if err != nil {
		t.Fatal(err)
	}

	defer clear(k3)

	if bytes.Equal(k1, k3) {
		t.Fatal("History salt separation failed")
	}
}

func TestLinuxChatMissingSalt(t *testing.T) {

	root := filepath.Join(t.TempDir(), "chat")

	if err := ensureVaultDir(root); err != nil {
		t.Fatal(err)
	}

	if err := writeNewChatFile(
		filepath.Join(root, "existing-data"),
		[]byte("synthetic"),
	); err != nil {
		t.Fatal(err)
	}

	if _, err := chatHistorySalt(root); err == nil {
		t.Fatal("Unexpected history key reset")
	}
}
