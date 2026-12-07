package engine

import (
	"bytes"
	"encoding/base64"
	"os"
	"testing"
	"time"
)

func TestChatHistoryRoundTrip(t *testing.T) {
	dir := t.TempDir()
	key := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	h, e := newChatHistory(dir, "wallet/peer", key)
	if e != nil {
		t.Fatal(e)
	}
	m := []Message{{"out", "private message marker", time.Now().UTC().Format(time.RFC3339Nano)}}
	if e = h.save("contact-a", m); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(h.path("contact-a"))
	if e != nil || bytes.Contains(raw, []byte(m[0].Text)) {
		t.Fatal("plaintext or read failure")
	}
	h2, e := newChatHistory(dir, "wallet/peer", key)
	if e != nil {
		t.Fatal(e)
	}
	got, e := h2.load("contact-a")
	if e != nil || len(got) != 1 || got[0] != m[0] {
		t.Fatal("restore", e)
	}
	if e = h2.save("contact-a", m); e != nil {
		t.Fatal(e)
	}
	raw2, _ := os.ReadFile(h.path("contact-a"))
	if bytes.Equal(raw, raw2) {
		t.Fatal("nonce reused")
	}
	if e = os.WriteFile(h.path("contact-b"), raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = h.load("contact-b"); e == nil {
		t.Fatal("contact swap accepted")
	}
	other, _ := newChatHistory(dir, "other-wallet", key)
	if _, e = other.load("contact-a"); e == nil {
		t.Fatal("wallet swap accepted")
	}
	wrong, _ := newChatHistory(dir, "wallet/peer", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{8}, 32)))
	if _, e = wrong.load("contact-a"); e == nil {
		t.Fatal("wrong key accepted")
	}
	raw2[len(raw2)-1] ^= 1
	if e = os.WriteFile(h.path("contact-a"), raw2, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = h.load("contact-a"); e == nil {
		t.Fatal("tamper accepted")
	}
}
func TestChatHistoryLimits(t *testing.T) {
	h, e := newChatHistory(t.TempDir(), "scope", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if e != nil {
		t.Fatal(e)
	}
	if m, e := h.load("new"); e != nil || len(m) != 0 {
		t.Fatal(e)
	}
	if e = h.save("new", make([]Message, 201)); e == nil {
		t.Fatal("limit ignored")
	}
	if e = h.save("new", []Message{{"in", "x", "invalid"}}); e == nil {
		t.Fatal("invalid timestamp accepted")
	}
}
