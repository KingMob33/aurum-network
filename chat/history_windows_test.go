//go:build windows

package main

import (
	"bytes"
	"crypto/rand"
	"path/filepath"
	"reflect"
	"testing"
)

func TestWindowsDPAPI(t *testing.T) {
	key := make([]byte, 32)
	if _, e := rand.Read(key); e != nil {
		t.Fatal(e)
	}
	b, e := dpapi(key, true)
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(b, key) {
		t.Fatal("plaintext key")
	}
	v, e := dpapi(b, false)
	if e != nil || !bytes.Equal(v, key) {
		t.Fatalf("DPAPI roundtrip: %v", e)
	}
	dir := t.TempDir()
	h, e := openHistory(dir, "windows-test", func(b []byte) ([]byte, error) { return dpapi(b, true) }, func(b []byte) ([]byte, error) { return dpapi(b, false) }, replaceWindows)
	if e != nil {
		t.Fatal(e)
	}
	m := []Message{{"in", "test", "2026-11-30T12:00:00Z"}}
	if e = h.save("contact", m); e != nil {
		t.Fatal(e)
	}
	if e = h.save("contact", m); e != nil {
		t.Fatal(e)
	}
	got, e := h.load("contact")
	if e != nil || !reflect.DeepEqual(got, m) {
		t.Fatal("windows reload failed")
	}
	t.Setenv("LOCALAPPDATA", filepath.Join(dir, "profile"))
	_, unlock, e := initWindowsHistory("test")
	if e != nil {
		t.Fatal(e)
	}
	defer unlock()
	if _, release, e := initWindowsHistory("test"); e == nil {
		release()
		t.Fatal("duplicate store lock accepted")
	}
}
