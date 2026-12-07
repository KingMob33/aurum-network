package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// Fake protector only for isolated tests; never used in the application.
func testProtect(b []byte) ([]byte, error) { return append([]byte("TEST-ONLY:"), b...), nil }
func testUnprotect(b []byte) ([]byte, error) {
	if !bytes.HasPrefix(b, []byte("TEST-ONLY:")) {
		return nil, errors.New("bad test key")
	}
	return append([]byte(nil), b[10:]...), nil
}
func TestHistoryRoundTrip(t *testing.T) {
	dir := t.TempDir()
	h, e := openHistory(dir, "identity-A", testProtect, testUnprotect, os.Rename)
	if e != nil {
		t.Fatal(e)
	}
	msgs := []Message{{"in", "sensitive test message", "2026-11-30T12:00:00Z"}, {"out", "reply", "2026-11-30T12:00:01Z"}}
	if e = h.save("contact-A", msgs); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(h.path("contact-A"))
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(raw, []byte(msgs[0].Text)) {
		t.Fatal("plaintext in history")
	}
	h2, e := openHistory(dir, "identity-A", testProtect, testUnprotect, os.Rename)
	if e != nil {
		t.Fatal(e)
	}
	got, e := h2.load("contact-A")
	if e != nil || !reflect.DeepEqual(got, msgs) {
		t.Fatalf("reload failed: %v", e)
	}
	if e = h2.save("contact-A", msgs); e != nil {
		t.Fatal(e)
	}
	raw2, e := os.ReadFile(h.path("contact-A"))
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Equal(raw, raw2) {
		t.Fatal("nonce reuse")
	}
	if e = os.WriteFile(h.path("contact-B"), raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = h2.load("contact-B"); e == nil {
		t.Fatal("cross-contact ciphertext accepted")
	}
	h3, e := openHistory(dir, "identity-B", testProtect, testUnprotect, os.Rename)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = h3.load("contact-A"); e == nil {
		t.Fatal("cross-identity ciphertext accepted")
	}
	h2.replace = func(string, string) error { return errors.New("simulated write failure") }
	if e = h2.save("contact-A", nil); e == nil {
		t.Fatal("write failure not returned")
	}
	got, e = h.load("contact-A")
	if e != nil || !reflect.DeepEqual(got, msgs) {
		t.Fatal("original lost")
	}
	h2.replace = os.Rename
	if e = h2.save("contact-A", []Message{}); e != nil {
		t.Fatal(e)
	}
	got, e = h.load("contact-A")
	if e != nil || len(got) != 0 {
		t.Fatal("clear failed")
	}
	raw[len(raw)-1] ^= 1
	if e = os.WriteFile(h.path("contact-A"), raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = h.load("contact-A"); e == nil {
		t.Fatal("tampering accepted")
	}
	if e = os.Remove(filepath.Join(dir, "key.dpapi")); e != nil {
		t.Fatal(e)
	}
	if _, e = openHistory(dir, "identity-A", testProtect, testUnprotect, os.Rename); e == nil {
		t.Fatal("missing key silently regenerated")
	}
}
