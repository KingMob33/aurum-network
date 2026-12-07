package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestRecoveryFiles(t *testing.T) {
	dir := t.TempDir()

	original := filepath.Join(dir, "original.dpapi")
	restored := filepath.Join(dir, "restored.dpapi")
	backup := filepath.Join(dir, "backup.aur")

	password := []byte("AURUM-TEST-ONLY-recovery-password")
	defer wipePeerBytes(password)

	id, err := generatePeerKey(original)
	if err != nil {
		t.Fatal(err)
	}

	before, err := os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}

	exported, err := exportPeerRecovery(
		original, backup, password,
	)

	if err != nil || exported != id {
		t.Fatalf("export failed: %v", err)
	}

	backupBefore, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}

	if _, err = exportPeerRecovery(
		original, backup, password,
	); err == nil {
		t.Fatal("existing backup overwritten")
	}

	other, err := generatePeerKey(
		filepath.Join(dir, "other.dpapi"),
	)
	if err != nil {
		t.Fatal(err)
	}

	if _, err = importPeerRecovery(
		backup, restored, password, other,
	); err == nil {
		t.Fatal("incorrect Peer ID accepted")
	}

	if _, err = os.Stat(restored); !os.IsNotExist(err) {
		t.Fatal("failed recovery created a key")
	}

	wrong := []byte("AURUM-WRONG-TEST-PASSWORD")
	defer wipePeerBytes(wrong)

	if _, err = importPeerRecovery(
		backup, restored, wrong, id,
	); err == nil {
		t.Fatal("incorrect password accepted")
	}

	if _, err = os.Stat(restored); !os.IsNotExist(err) {
		t.Fatal("failed password created a key")
	}

	recovered, err := importPeerRecovery(
		backup, restored, password, id,
	)

	if err != nil || recovered != id {
		t.Fatalf("import failed: %v", err)
	}

	a, err := readPeerKey(original, false)
	if err != nil {
		t.Fatal(err)
	}
	defer wipePeerBytes(a)

	b, err := readPeerKey(restored, false)
	if err != nil {
		t.Fatal(err)
	}
	defer wipePeerBytes(b)

	if !bytes.Equal(a, b) {
		t.Fatal("recovered key differs")
	}

	restoredBefore, err := os.ReadFile(restored)
	if err != nil {
		t.Fatal(err)
	}

	if _, err = importPeerRecovery(
		backup, restored, password, id,
	); err == nil {
		t.Fatal("existing key overwritten")
	}

	for path, expected := range map[string][]byte{
		original: before,
		backup:   backupBefore,
		restored: restoredBefore,
	} {
		actual, err := os.ReadFile(path)

		if err != nil || !bytes.Equal(actual, expected) {
			t.Fatal("existing file changed")
		}
	}

	t.Log("RECOVERY EXPORT: PASS")
	t.Log("RECOVERY IMPORT: PASS")
	t.Log("PEER ID PRESERVED: PASS")
	t.Log("DPAPI RESTORE: PASS")
	t.Log("WRONG PASSWORD AND ID REJECTED: PASS")
	t.Log("NO OVERWRITE: PASS")
}

func TestRecoveryMoveNoOverwrite(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "source")
	dst := filepath.Join(dir, "destination")

	if err := os.WriteFile(src, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(dst, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}

	if err := recoveryMoveNew(src, dst); err == nil {
		t.Fatal("existing destination replaced")
	}

	a, err := os.ReadFile(src)
	if err != nil || string(a) != "new" {
		t.Fatal("source changed")
	}

	b, err := os.ReadFile(dst)
	if err != nil || string(b) != "original" {
		t.Fatal("destination changed")
	}

	t.Log("WINDOWS NO-REPLACE MOVE: PASS")
}
