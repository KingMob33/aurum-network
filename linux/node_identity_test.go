package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Test fixtures are independent of the developer's machine.
func init() { localNodeID = strings.Repeat("a", 40) }
func TestParseLocalNodeIdentity(t *testing.T) {
	for _, s := range []string{strings.Repeat("a", 40), strings.Repeat("b", 40)} {
		if got, e := parseLocalNodeID([]byte(s + "\n")); e != nil || got != s {
			t.Fatal("valid ID rejected")
		}
	}
	for _, s := range []string{"", strings.Repeat("0", 40), strings.Repeat("a", 39), strings.Repeat("A", 40), strings.Repeat("g", 40), strings.Repeat("a", 40) + " extra"} {
		if _, e := parseLocalNodeID([]byte(s)); e == nil {
			t.Fatal("invalid ID accepted")
		}
	}
}
func TestIdentityIntegrity(t *testing.T) {
	p := filepath.Join(t.TempDir(), "public-file")
	data := []byte("test genesis")
	if e := os.WriteFile(p, data, 0600); e != nil {
		t.Fatal(e)
	}
	expected := fmt.Sprintf("%x", sha256.Sum256(data))
	if e := verifyIdentityFile(p, expected, 1024); e != nil {
		t.Fatal(e)
	}
	if e := verifyIdentityFile(p, strings.Repeat("0", 64), 1024); e == nil {
		t.Fatal("bad hash accepted")
	}
	if e := verifyIdentityFile(p, expected, 2); e == nil {
		t.Fatal("oversize file accepted")
	}
	link := p + "-link"
	if e := os.Symlink(p, link); e != nil {
		t.Fatal(e)
	}
	if e := verifyIdentityFile(link, expected, 1024); e == nil {
		t.Fatal("symlink accepted")
	}
}
