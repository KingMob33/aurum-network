package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAMD64Preserved(t *testing.T) {
	name, hash, err := localBinaryForArch("amd64")
	if err != nil ||
		name != "aurumd-testnet2-linux-amd64" ||
		hash != localBinarySHA {
		t.Fatal("AMD64 regression")
	}
}

func TestARM64MissingPin(t *testing.T) {
	old := localARM64BinarySHA
	defer func() { localARM64BinarySHA = old }()

	localARM64BinarySHA = ""
	if _, _, err := localBinaryForArch("arm64"); err == nil {
		t.Fatal("Missing pin accepted")
	}
}

func TestARM64ValidPin(t *testing.T) {
	old := localARM64BinarySHA
	defer func() { localARM64BinarySHA = old }()

	localARM64BinarySHA = strings.Repeat("a", 64)

	name, hash, err := localBinaryForArch("arm64")

	if err != nil ||
		name != "aurumd-testnet2-linux-arm64" ||
		hash != localARM64BinarySHA {
		t.Fatal("Valid ARM64 pin rejected")
	}
}

func TestARM64InvalidPins(t *testing.T) {
	old := localARM64BinarySHA
	defer func() { localARM64BinarySHA = old }()

	for _, pin := range []string{
		"invalid",
		strings.Repeat("z", 64),
		strings.Repeat("a", 63),
		strings.Repeat("A", 64),
	} {
		localARM64BinarySHA = pin

		if _, _, err := localBinaryForArch("arm64"); err == nil {
			t.Fatal("Invalid pin accepted")
		}
	}
}

func TestUnsupportedArchitecture(t *testing.T) {
	if _, _, err := localBinaryForArch("386"); err == nil {
		t.Fatal("Unsupported architecture accepted")
	}
}

func TestBinaryIntegrity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "binary")
	data := []byte("AURUM ARM64 TEST")

	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}

	h := sha256.Sum256(data)
	expected := hex.EncodeToString(h[:])

	if err := verifyIdentityFile(path, expected, 1024); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte("modified"), 0600); err != nil {
		t.Fatal(err)
	}

	if verifyIdentityFile(path, expected, 1024) == nil {
		t.Fatal("Modified binary accepted")
	}
}

func TestUnsafeFilePermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "binary")
	data := []byte("AURUM TEST")

	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}

	if err := os.Chmod(path, 0666); err != nil {
		t.Fatal(err)
	}

	h := sha256.Sum256(data)

	if verifyIdentityFile(path, hex.EncodeToString(h[:]), 1024) == nil {
		t.Fatal("Unsafe permissions accepted")
	}
}
