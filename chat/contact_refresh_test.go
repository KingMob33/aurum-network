package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
)

func TestApplyContactRenewal(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	pid, err := peer.Decode("12D3KooWKaQ6TV6PSikhm9katmxbnsvB4Lw1eDmPSSxgfcZWrLFF")
	if err != nil {
		t.Fatal(err)
	}
	makeCert := func(issued time.Time) *Cert {
		c := &Cert{PID: pid, Expiry: issued.Add(30 * 24 * time.Hour), Digest: fmt.Sprint(issued.Unix())}
		c.Identity.Wallet = "aur1patpu7xakt0k7zv63wwkjfqp5lrjz5tph28hnz"
		c.Identity.Peer = pid.String()
		c.Identity.Network = chain
		c.Identity.Genesis = genesis
		c.Raw = []byte(fmt.Sprintf(`{"identity":{"issued_at":%d}}`, issued.Unix()))
		return c
	}
	old := makeCert(now.Add(-24 * time.Hour))
	next := makeCert(now)
	c := &Contact{Cert: old, Entry: Entry{Alias: "Preserve alias", Certificate: old.Raw}, messages: []Message{{"in", "preserve message", "test"}}}
	a := &App{dir: t.TempDir()}
	path := filepath.Join(a.dir, old.Identity.Wallet+".json")
	initial, err := json.MarshalIndent(c.Entry, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	// Missing file: fail without changing memory.
	if ok, err := a.applyContactRenewal(c, next); ok || err == nil || c.Cert != old {
		t.Fatal("missing file did not fail closed")
	}
	if err := os.WriteFile(path, initial, 0600); err != nil {
		t.Fatal(err)
	}
	bad := *next
	bad.PID = peer.ID("other")
	if ok, err := a.applyContactRenewal(c, &bad); ok || err == nil {
		t.Fatal("peer change accepted")
	}
	actual, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(initial, actual) || c.Cert != old {
		t.Fatal("rejected update changed state")
	}
	if ok, err := a.applyContactRenewal(c, next); !ok || err != nil {
		t.Fatalf("renewal failed: %v", err)
	}
	if c.Cert != next || c.Entry.Alias != "Preserve alias" || len(c.messages) != 1 {
		t.Fatal("contact data lost")
	}
	actual, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var stored Entry
	if json.Unmarshal(actual, &stored) != nil || stored.Alias != c.Entry.Alias {
		t.Fatal("renewed file invalid")
	}
	compact, err := compactContactCert(stored.Certificate)
	if err != nil || !bytes.Equal(compact, next.Raw) {
		t.Fatal("renewed certificate not persisted")
	}
	if ok, err := a.applyContactRenewal(c, old); ok || err == nil {
		t.Fatal("rollback accepted")
	}
	if ok, err := a.applyContactRenewal(c, next); ok || err != nil {
		t.Fatal("identical certificate not treated as no-op")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(actual, after) {
		t.Fatal("rollback or no-op changed file")
	}
	t.Log("CONTACT PERSISTENCE, ALIAS, HISTORY AND ROLLBACK: PASS")
}
