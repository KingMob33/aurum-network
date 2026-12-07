package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
	"testing"
	"time"
)

func TestVerifiedDeviceDetection(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	wallet := "aur1patpu7xakt0k7zv63wwkjfqp5lrjz5tph28hnz"
	makeCert := func(issued time.Time) *Cert {
		t.Helper()
		key, _, err := crypto.GenerateEd25519Key(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		pid, err := peer.IDFromPrivateKey(key)
		if err != nil {
			t.Fatal(err)
		}
		c := &Cert{PID: pid, Expiry: issued.Add(30 * 24 * time.Hour), Digest: pid.String()}
		c.Identity.Wallet = wallet
		c.Identity.Peer = pid.String()
		c.Identity.Network = chain
		c.Identity.Genesis = genesis
		c.Raw, _ = json.Marshal(map[string]any{"identity": map[string]any{"issued_at": issued.Unix()}})
		return c
	}
	old, next := makeCert(now.Add(-2*time.Hour)), makeCert(now.Add(-time.Hour))

	c := &Contact{Cert: old, Entry: Entry{Certificate: old.Raw, Alias: "unchanged"}}
	a := &App{own: &Cert{}, contacts: map[string]*Contact{old.Identity.Wallet: c}}
	reject := func(label string, candidate *Cert) {
		t.Helper()
		err := a.noteVerifiedDeviceChange(c, old, candidate)
		if err == nil || errors.Is(err, errDeviceChangeDetected) || c.deviceChangePendingLocked() || c.Cert != old {
			t.Fatalf("%s incorrectly accepted: %v", label, err)
		}
	}
	bad := *next
	bad.Identity.Wallet = "wrong"
	reject("wrong wallet", &bad)
	bad = *next
	bad.Identity.Genesis = "wrong"
	reject("wrong genesis", &bad)
	bad = *next
	bad.Expiry = time.Now().Add(-time.Second)
	reject("expired", &bad)
	reject("same peer", old)
	c.Entry.RetiredPeers = []string{next.PID.String()}
	reject("retired peer", next)
	c.Entry.RetiredPeers = nil
	c.Entry.Status = "removed"
	reject("removed", next)
	c.Entry.Status = ""
	if err := a.noteVerifiedDeviceChange(c, old, next); !errors.Is(err, errDeviceChangeDetected) {
		t.Fatal(err)
	}
	if !c.deviceChangePendingLocked() || c.Cert != old || c.Entry.Alias != "unchanged" || len(c.Entry.RetiredPeers) != 0 {
		t.Fatal("detection changed accepted contact")
	}
	c.Cert = next
	if c.deviceChangePendingLocked() {
		t.Fatal("stale indicator after approval")
	}
	t.Log("VERIFIED DETECTION WITHOUT ROTATION: PASS")
}
