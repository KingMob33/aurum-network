package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTestnetHistoryProfile(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	t.Setenv("AURUM_CHAT_HISTORY_PROFILE", "testnet-1")

	scope := "aurum-testnet-1-history-test"

	_, closeHistory, err := initWindowsHistory(scope)
	if err != nil {
		t.Fatal(err)
	}
	defer closeHistory()

	expected := filepath.Join(
		root, "AurumDesktopTestnet1",
		"chat-history-v053", digest(scope),
	)

	if _, err := os.Stat(expected); err != nil {
		t.Fatal("testnet history missing:", err)
	}

	for _, legacy := range []string{
		"AurumDesktopWallet",
		"AurumDesktopPublicAlpha",
		"AurumDesktopPublicAlphaAudit15O",
	} {
		if _, err := os.Stat(filepath.Join(root, legacy)); !os.IsNotExist(err) {
			t.Fatal("unexpected legacy storage:", legacy)
		}
	}

	t.Log("TESTNET HISTORY ISOLATION: PASS")
}
