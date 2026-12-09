package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const localBinarySHA = "b914dd8846cb7a28e9b5f105c045603ca77b5505bce1154626134fa82bd3fc2e"
const localGenesisSHA = "cfc0e1d7630db99a12ea6b6504e541aa0eaf6b51a1213d15685e42e77ca2af45"

// Set once before the UI starts, never learned from the RPC itself.
var localNodeID string
var localIdentityErr error
var nodeIdentityPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

func validNodeIdentity(id string) bool {
	return nodeIdentityPattern.MatchString(id) && id != strings.Repeat("0", 40)
}

func parseLocalNodeID(raw []byte) (string, error) {
	id := strings.TrimSpace(string(raw))
	if !validNodeIdentity(id) {
		return "", errors.New("Invalid local node identity")
	}
	return id, nil
}

func verifyIdentityFile(path, expected string, max int64) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > max || info.Mode().Perm()&0022 != 0 {
		return errors.New("Missing or unsafe node file: " + filepath.Base(path))
	}
	f, err := os.Open(path)
	if err != nil {
		return errors.New("Cannot open node file: " + filepath.Base(path))
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return errors.New("Node file changed during verification")
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, max+1))
	if err != nil || n != info.Size() || hex.EncodeToString(h.Sum(nil)) != expected {
		return errors.New("Integrity verification failed: " + filepath.Base(path))
	}
	return nil
}

func readLocalNodeIdentity() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", errors.New("Home directory unavailable")
	}
	bin := filepath.Join(home, "AURUM", "bin", "aurumd-testnet2-linux-amd64")
	root := filepath.Join(home, ".aurum-linux-testnet-2")
	if err = verifyIdentityFile(bin, localBinarySHA, 512<<20); err != nil {
		return "", err
	}
	if err = verifyIdentityFile(filepath.Join(root, "config", "genesis.json"), localGenesisSHA, 64<<20); err != nil {
		return "", err
	}
	// Check that a private node key already exists. Do not read or print it.
	key, err := os.Lstat(filepath.Join(root, "config", "node_key.json"))
	if err != nil || !key.Mode().IsRegular() || key.Size() <= 0 || key.Size() > 65536 || key.Mode().Perm()&0077 != 0 {
		return "", errors.New("Existing private node key missing or unsafe; no automatic regeneration")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, bin, "comet", "show-node-id", "--home", root).Output()
	if err != nil || len(raw) > 256 {
		return "", errors.New("Cannot derive identity from existing local node")
	}
	id, err := parseLocalNodeID(raw)
	if err == nil && id == nodeID {
		return "", errors.New("Local identity must not match the remote API node")
	}
	return id, err
}
