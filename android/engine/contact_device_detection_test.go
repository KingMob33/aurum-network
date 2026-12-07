package engine

import (
	"errors"
	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"testing"
	"time"
)

func TestVerifiedDeviceDetection(t *testing.T) {
	priv, err := secp.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	defer priv.Zero()
	now := time.Now().Unix()
	old := refreshTestCert(t, priv, refreshTestPeer(t), now-120)
	next := refreshTestCert(t, priv, refreshTestPeer(t), now-60)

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
