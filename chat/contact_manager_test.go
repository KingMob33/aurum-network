//go:build windows

package main

import (
	"encoding/json"
	"github.com/libp2p/go-libp2p/core/peer"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestContactManagerPersistence(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	pid, err := peer.Decode("12D3KooWKaQ6TV6PSikhm9katmxbnsvB4Lw1eDmPSSxgfcZWrLFF")
	if err != nil {
		t.Fatal(err)
	}
	makeCert := func(issued time.Time) *Cert {
		c := &Cert{PID: pid, Expiry: issued.Add(30 * 24 * time.Hour), Digest: issued.String()}
		c.Identity.Wallet = "aur1patpu7xakt0k7zv63wwkjfqp5lrjz5tph28hnz"
		c.Identity.Peer = pid.String()
		c.Identity.Network = chain
		c.Identity.Genesis = genesis
		c.Raw, _ = json.Marshal(map[string]any{"identity": map[string]any{"issued_at": issued.Unix()}})
		return c
	}
	old, next := makeCert(now.Add(-time.Hour)), makeCert(now)
	wallet := old.Identity.Wallet
	c := &Contact{Cert: old, Entry: Entry{Alias: "Old", Certificate: old.Raw}, messages: []Message{{"in", "preserve", "test"}}}
	a := &App{dir: t.TempDir(), contacts: map[string]*Contact{wallet: c, "other": {Entry: Entry{Alias: "Samsung"}}}}
	path := filepath.Join(a.dir, wallet+".json")
	initial, _ := json.Marshal(c.Entry)
	if err = os.WriteFile(path, initial, 0600); err != nil {
		t.Fatal(err)
	}
	if err = a.changeContact(wallet, "rename", "samsung"); err == nil {
		t.Fatal("duplicate alias accepted")
	}
	if err = a.changeContact(wallet, "rename", "bad\nname"); err == nil {
		t.Fatal("control character accepted")
	}
	if err = a.changeContact(wallet, "rename", "Client A"); err != nil {
		t.Fatal(err)
	}
	if err = a.changeContact(wallet, "archive", ""); err != nil {
		t.Fatal(err)
	}
	if changed, err := a.applyContactRenewal(c, next); !changed || err != nil {
		t.Fatalf("renewal: %v", err)
	}
	if c.Entry.Alias != "Client A" || c.Entry.Status != "archived" || len(c.messages) != 1 || c.Cert != next {
		t.Fatal("metadata or history lost")
	}
	if err = a.changeContact(wallet, "remove", ""); err != nil {
		t.Fatal(err)
	}
	if changed, err := a.applyContactRenewal(c, old); changed || err == nil {
		t.Fatal("removed contact accepted renewal")
	}
	if err = a.changeContact(wallet, "rename", "No"); err == nil {
		t.Fatal("removed contact renamed")
	}
	var stored Entry
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Status != "removed" || stored.Alias != "Client A" {
		t.Fatal("status not persisted")
	}
	if err = a.changeContact(wallet, "restore", ""); err != nil {
		t.Fatal(err)
	}
	if c.Entry.Status != "" || c.Cert != next || len(c.messages) != 1 {
		t.Fatal("restore lost data")
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err = a.changeContact(wallet, "rename", "Unexpected"); err == nil || c.Entry.Alias != "Client A" {
		t.Fatal("failed write changed memory")
	}
}
