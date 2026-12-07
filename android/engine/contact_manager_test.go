package engine

import (
	"encoding/json"
	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAndroidContactManager(t *testing.T) {
	k, e := secp.GeneratePrivateKey()
	if e != nil {
		t.Fatal(e)
	}
	defer k.Zero()
	p := refreshTestPeer(t)
	now := time.Now().Unix()
	old := refreshTestCert(t, k, p, now-120)
	next := refreshTestCert(t, k, p, now-60)
	wallet := old.Identity.Wallet
	c := &Contact{Cert: old, Entry: Entry{Alias: "Old", Certificate: old.Raw}, messages: []Message{{"in", "preserve", "test"}}}
	a := &App{dir: t.TempDir(), contacts: map[string]*Contact{wallet: c, "other": {Entry: Entry{Alias: "Existing"}}}}
	path := filepath.Join(a.dir, wallet+".json")
	raw, _ := json.Marshal(c.Entry)
	if e = os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if e = a.changeContact(wallet, "rename", "existing"); e == nil {
		t.Fatal("duplicate alias")
	}
	if e = a.changeContact(wallet, "rename", "New"); e != nil {
		t.Fatal(e)
	}
	if e = a.changeContact(wallet, "archive", ""); e != nil {
		t.Fatal(e)
	}
	if changed, e := a.applyContactCertificate(c, next); e != nil || !changed {
		t.Fatal("refresh", e)
	}
	var stored Entry
	raw, e = os.ReadFile(path)
	if e != nil || json.Unmarshal(raw, &stored) != nil || stored.Alias != "New" || stored.Status != "archived" || len(c.messages) != 1 {
		t.Fatal("metadata lost")
	}
	if e = a.changeContact(wallet, "remove", ""); e != nil {
		t.Fatal(e)
	}
	if _, e = a.applyContactCertificate(c, next); e == nil {
		t.Fatal("removed refresh")
	}
	if e = a.changeContact(wallet, "restore", ""); e != nil || c.Entry.Status != "" {
		t.Fatal("restore", e)
	}
	if e = os.Remove(path); e != nil {
		t.Fatal(e)
	}
	if e = a.changeContact(wallet, "rename", "Missing"); e == nil || c.Entry.Alias != "New" {
		t.Fatal("write failure changed alias")
	}
}
