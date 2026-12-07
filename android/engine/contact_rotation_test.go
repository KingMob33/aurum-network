package engine

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSecureContactRotation(t *testing.T) {
	priv, err := secp.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	defer priv.Zero()
	own, err := secp.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	defer own.Zero()
	now := time.Now().Unix()
	old := refreshTestCert(t, priv, refreshTestPeer(t), now-120)
	next := refreshTestCert(t, priv, refreshTestPeer(t), now-60)
	h, err := newChatHistory(t.TempDir(), "rotation-test", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	a := &App{dir: t.TempDir(), contacts: map[string]*Contact{}, own: refreshTestCert(t, own, refreshTestPeer(t), now-120), history: h}
	if err = a.install(Entry{Alias: "original", Certificate: old.Raw}, true); err != nil {
		t.Fatal(err)
	}
	c := a.get(old.Identity.Wallet)
	oldID := c.historyID()
	c.add("in", "old history")
	if err = c.outbox.enqueue("old pending"); err != nil {
		t.Fatal(err)
	}
	if _, err = c.outbox.prepareReliable(); err != nil {
		t.Fatal(err)
	}
	if err = c.outbox.enqueue("second pending"); err != nil {
		t.Fatal(err)
	}
	if err = c.inbox.accept("0123456789abcdef0123456789abcdef", "old reliable message"); err != nil {
		t.Fatal(err)
	}
	paths := []string{h.path(oldID), c.outbox.path(), c.inbox.path()}
	before := make([][]byte, len(paths))
	for j, p := range paths {
		before[j], err = os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err = a.rotateContactCertificate(c, next.Raw, old.Digest, "wrong"); err == nil {
		t.Fatal("unapproved candidate accepted")
	}
	if err = a.rotateContactCertificate(c, next.Raw, "wrong", next.Digest); err == nil {
		t.Fatal("stale approval accepted")
	}
	forged := append([]byte(nil), next.Raw...)
	var f certificate
	if err = json.Unmarshal(forged, &f); err != nil {
		t.Fatal(err)
	}
	f.Signature[0] ^= 1
	forged, _ = json.Marshal(f)
	if err = a.rotateContactCertificate(c, forged, old.Digest, next.Digest); err == nil {
		t.Fatal("forged certificate accepted")
	}
	originalDir := a.dir
	a.dir = filepath.Join(a.dir, "missing")
	if err = a.rotateContactCertificate(c, next.Raw, old.Digest, next.Digest); err == nil || c.Cert.Digest != old.Digest {
		t.Fatal("failed persistence changed identity")
	}
	a.dir = originalDir
	if err = a.rotateContactCertificate(c, next.Raw, old.Digest, next.Digest); err != nil {
		t.Fatal(err)
	}
	if c.Entry.Alias != "original" || c.Cert.Digest != next.Digest || len(c.Entry.RetiredPeers) != 1 || c.Entry.RetiredPeers[0] != old.PID.String() || len(c.messages) != 0 || len(c.outbox.records) != 0 || len(c.inbox.state.Seen) != 0 || c.readyToFlush() {
		t.Fatal("rotation state invalid")
	}
	for j, p := range paths {
		after, e := os.ReadFile(p)
		if e != nil || !bytes.Equal(before[j], after) {
			t.Fatal("old archive changed", e)
		}
	}
	raw, err := os.ReadFile(filepath.Join(a.dir, old.Identity.Wallet+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var entry Entry
	if err = json.Unmarshal(raw, &entry); err != nil {
		t.Fatal(err)
	}
	a2 := &App{dir: a.dir, contacts: map[string]*Contact{}, own: a.own, history: h}
	if err = a2.install(entry, false); err != nil {
		t.Fatal(err)
	}
	c2 := a2.get(old.Identity.Wallet)
	if c2.Cert.Digest != next.Digest || len(c2.Entry.RetiredPeers) != 1 || c2.readyToFlush() || len(c2.outbox.records) != 0 {
		t.Fatal("restart opened old queue")
	}
	reused := refreshTestCert(t, priv, old.PID, now-30)
	if err = a2.rotateContactCertificate(c2, reused.Raw, next.Digest, reused.Digest); err == nil {
		t.Fatal("retired peer reactivated")
	}
}
