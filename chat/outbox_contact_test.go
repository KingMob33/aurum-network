package main

import (
	"github.com/libp2p/go-libp2p/core/peer"
	"os"
	"testing"
	"time"
)

func TestOfflineContactSendAndPolicy(t *testing.T) {
	h, err := openHistory(t.TempDir(), "scope", testProtect, testUnprotect, os.Rename)
	if err != nil {
		t.Fatal(err)
	}
	q, err := openOutbox(h, "wallet")
	if err != nil {
		t.Fatal(err)
	}
	own := &Cert{Expiry: time.Now().Add(time.Hour)}
	pid, err := peer.Decode("12D3KooWKaQ6TV6PSikhm9katmxbnsvB4Lw1eDmPSSxgfcZWrLFF")
	if err != nil {
		t.Fatal(err)
	}
	c := &Contact{Cert: &Cert{PID: pid, Expiry: time.Now().Add(time.Hour)}, outbox: q}
	if err = c.send("offline test", own, pid.String()); err != nil {
		t.Fatal(err)
	}
	if len(q.records) != 1 || q.records[0].Status != outboxPending {
		t.Fatal("offline send not queued")
	}
	c.flushOutbox(own)
	if q.pendingIndex() != 0 {
		t.Fatal("offline flush lost pending item")
	}
	for _, status := range []string{"archived", "removed"} {
		c.Entry.Status = status
		if err = c.send("blocked", own, pid.String()); err == nil {
			t.Fatal("inactive contact accepted")
		}
	}
	c.Entry.Status = ""
	c.Cert.Expiry = time.Now().Add(-time.Hour)
	if err = c.send("expired", own, pid.String()); err == nil {
		t.Fatal("expired contact accepted")
	}
	c.Cert.Expiry = time.Now().Add(time.Hour)
	own.Expiry = time.Now().Add(-time.Hour)
	if err = c.send("expired", own, pid.String()); err == nil {
		t.Fatal("expired local identity accepted")
	}
	if len(q.records) != 1 {
		t.Fatal("blocked messages entered queue")
	}
}
