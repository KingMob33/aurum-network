//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPublicAlphaHistoryIsolation(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)

	scope := "aurum-isolation-test"

	legacy := filepath.Join(
		root, "AurumDesktopWallet",
		"chat-history-v053", digest(scope),
	)

	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}

	sentinel := filepath.Join(legacy, "preserve.txt")

	if err := os.WriteFile(sentinel, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		profile   string
		directory string
	}{
		{"", "AurumDesktopPublicAlpha"},
		{"public-alpha", "AurumDesktopPublicAlpha"},
		{"audit-15o", "AurumDesktopPublicAlphaAudit15O"},
	} {
		t.Setenv("AURUM_CHAT_HISTORY_PROFILE", tc.profile)

		h, closeLock, err := initWindowsHistory(scope)

		if err != nil {
			t.Fatal(err)
		}

		expected := filepath.Join(
			root, tc.directory,
			"chat-history-v053", digest(scope),
		)

		closeLock()

		if h.dir != expected {
			t.Fatalf("unexpected directory: %s", h.dir)
		}

		if _, err := os.Stat(filepath.Join(expected, "key.dpapi")); err != nil {
			t.Fatal(err)
		}

		t.Log("PASS: history profile", tc.profile, tc.directory)
	}

	t.Setenv("AURUM_CHAT_HISTORY_PROFILE", "invalid-profile")

	_, closeLock, err := initWindowsHistory(scope)

	if err == nil {
		if closeLock != nil {
			closeLock()
		}
		t.Fatal("invalid profile accepted")
	}

	t.Log("PASS: invalid profile rejected")

	b, err := os.ReadFile(sentinel)

	if err != nil || string(b) != "preserve" {
		t.Fatal("legacy data modified")
	}

	entries, err := os.ReadDir(legacy)

	if err != nil || len(entries) != 1 {
		t.Fatal("unexpected legacy directory modification")
	}

	t.Log("PASS: legacy history preserved")
}
