package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
)

func TestAutomaticRotationPolicy(t *testing.T) {
	h, err := openHistory(t.TempDir(), "rotation-test", testProtect, testUnprotect, replaceWindows)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Truncate(time.Second)
	wallet := "aur1patpu7xakt0k7zv63wwkjfqp5lrjz5tph28hnz"
	makeCert := func(issued time.Time) *Cert {
		t.Helper()
		key, _, e := crypto.GenerateEd25519Key(rand.Reader)
		if e != nil {
			t.Fatal(e)
		}
		pid, e := peer.IDFromPrivateKey(key)
		if e != nil {
			t.Fatal(e)
		}
		c := &Cert{PID: pid, Expiry: issued.Add(30 * 24 * time.Hour), Digest: pid.String()}
		c.Identity.Wallet = wallet
		c.Identity.Peer = pid.String()
		c.Identity.Network = chain
		c.Identity.Genesis = genesis
		c.Raw, _ = json.Marshal(map[string]any{"identity": map[string]any{"issued_at": issued.Unix(), "peer_id": pid.String()}})
		return c
	}
	old, next, third := makeCert(now.Add(-3*time.Hour)), makeCert(now.Add(-2*time.Hour)), makeCert(now.Add(-time.Hour))
	msgs := []Message{{"in", "legacy history", now.Format(time.RFC3339)}}
	if err = h.save(wallet, msgs); err != nil {
		t.Fatal(err)
	}
	q, err := openOutbox(h, wallet)
	if err != nil {
		t.Fatal(err)
	}
	if err = q.enqueue("legacy pending"); err != nil {
		t.Fatal(err)
	}
	if _, err = q.prepareReliable(); err != nil {
		t.Fatal(err)
	}
	if err = q.enqueue("another pending"); err != nil {
		t.Fatal(err)
	}
	i, err := openInbox(h, wallet)
	if err != nil {
		t.Fatal(err)
	}
	if err = i.accept("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "legacy received"); err != nil {
		t.Fatal(err)
	}
	c := &Contact{Entry: Entry{Alias: "Legacy alias", Certificate: old.Raw}, Cert: old, history: h, messages: msgs, outbox: q, inbox: i}
	local := makeCert(now.Add(-time.Hour))
	local.Identity.Wallet = "aur1qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqq"
	a := &App{dir: t.TempDir(), own: local, contacts: map[string]*Contact{wallet: c}}
	path := filepath.Join(a.dir, wallet+".json")
	raw, err := json.Marshal(c.Entry)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	originals := map[string][]byte{}
	for _, p := range []string{h.path(wallet), q.path(), i.path()} {
		originals[p], err = os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
	}
	reject := func(label string, candidate *Cert, od, nd string) {
		t.Helper()
		if e := a.applyVerifiedRotation(c, candidate, od, nd); e == nil {
			t.Fatalf("%s accepted", label)
		}
		if c.Cert != old || c.outbox != q {
			t.Fatalf("%s changed memory", label)
		}
		after, e := os.ReadFile(path)
		if e != nil || !bytes.Equal(after, raw) {
			t.Fatalf("%s changed contact", label)
		}
	}
	reject("stale confirmation", next, "wrong", next.Digest)
	reject("changed candidate", next, old.Digest, "wrong")
	bad := *next
	bad.Identity.Wallet = "aur1wrong"
	reject("wrong wallet", &bad, old.Digest, next.Digest)
	bad = *next
	bad.Identity.Network = "wrong"
	reject("wrong network", &bad, old.Digest, next.Digest)
	bad = *next
	bad.Expiry = now.Add(-time.Second)
	reject("expired", &bad, old.Digest, next.Digest)
	orphan := h.path(wallet + "/" + next.PID.String())
	if err = os.WriteFile(orphan, []byte("orphan"), 0600); err != nil {
		t.Fatal(err)
	}
	reject("orphan storage", next, old.Digest, next.Digest)
	if err = os.Remove(orphan); err != nil {
		t.Fatal(err)
	}
	if err = a.rotateContactCertificate(c, []byte("{}"), old.Digest, next.Digest); err == nil {
		t.Fatal("invalid certificate accepted")
	}
	if a.autoRotationEnabled() || a.commitAutomaticRotation(c, old, next) == nil {
		t.Fatal("default enabled")
	}
	mux := http.NewServeMux()
	a.autoRotationRoutes(mux, func(w http.ResponseWriter, r *http.Request, method string) bool {
		if r.Method != method || r.Header.Get("X-Aurum-Token") != "test-token" {
			http.Error(w, "Forbidden", 403)
			return false
		}
		return true
	})
	request := func(body, token string, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", "/contacts/rotation/policy", strings.NewReader(body))
		r.Header.Set("X-Aurum-Token", token)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("policy route status %d want %d", w.Code, want)
		}
	}
	request(`{"enabled":true,"consent":"accept-wallet-signed-device-changes-v1"}`, "wrong-token", 403)
	request(`{"enabled":true}`, "test-token", 400)
	request(`{"enabled":true,"consent":"accept-wallet-signed-device-changes-v1"} {}`, "test-token", 400)
	if a.autoRotationEnabled() {
		t.Fatal("invalid request enabled rotation")
	}
	request(`{"enabled":true,"consent":"accept-wallet-signed-device-changes-v1"}`, "test-token", 204)
	if !a.autoRotationEnabled() {
		t.Fatal("route did not enable preference")
	}
	request(`{"enabled":false}`, "test-token", 204)
	if a.autoRotationEnabled() {
		t.Fatal("route did not disable preference")
	}
	if err = a.setAutoRotation(true); err != nil || !a.autoRotationEnabled() {
		t.Fatal("opt-in failed", err)
	}
	restarted := &App{dir: a.dir, own: a.own}
	if !restarted.autoRotationEnabled() {
		t.Fatal("preference lost after restart")
	}
	other := &App{dir: a.dir, own: old}
	if other.autoRotationEnabled() {
		t.Fatal("consent leaked to another profile")
	}
	if err = os.WriteFile(a.autoRotationPath(), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if a.autoRotationEnabled() || a.commitAutomaticRotation(c, old, next) == nil {
		t.Fatal("corrupt preference enabled")
	}
	if err = a.setAutoRotation(true); err != nil {
		t.Fatal(err)
	}
	if err = a.setAutoRotation(false); err != nil || a.autoRotationEnabled() || a.commitAutomaticRotation(c, old, next) == nil {
		t.Fatal("opt-out failed", err)
	}
	if err = a.setAutoRotation(true); err != nil {
		t.Fatal(err)
	}
	c.Entry.Status = "archived"
	if a.commitAutomaticRotation(c, old, next) == nil {
		t.Fatal("archived contact auto-rotated")
	}
	c.Entry.Status = ""
	if c.Cert.Digest != old.Digest {
		t.Fatal("policy test changed old identity")
	}
	if err = a.commitAutomaticRotation(c, old, next); err != nil {
		t.Fatal(err)
	}
	if c.Cert != next || c.Entry.Alias != "Legacy alias" || c.historyID() != wallet+"/"+next.PID.String() || len(c.messages) != 0 || len(c.outbox.records) != 0 || len(c.inbox.state.Seen) != 0 {
		t.Fatal("active storage incorrect")
	}
	if c.autoDeviceChangedPeer != next.PID.String() {
		t.Fatal("auto notification missing")
	}
	if len(c.Entry.RetiredPeers) != 1 || c.Entry.RetiredPeers[0] != old.PID.String() {
		t.Fatal("retired metadata missing")
	}
	disk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var legacy struct {
		Certificate json.RawMessage `json:"certificate"`
	}
	if json.Unmarshal(disk, &legacy) != nil || len(legacy.Certificate) != 0 {
		t.Fatal("old client can see active certificate")
	}
	var saved Entry
	if err = json.Unmarshal(disk, &saved); err != nil {
		t.Fatalf("restart contact decode: %v", err)
	}
	// MarshalIndent reformats embedded RawMessage. Compare compact JSON,
	// not the original whitespace. All certificate fields remain checked.
	savedCompact, err := compactContactCert(saved.Certificate)
	if err != nil {
		t.Fatal(err)
	}
	nextCompact, err := compactContactCert(next.Raw)
	if err != nil || !bytes.Equal(savedCompact, nextCompact) {
		t.Fatal("restart certificate content mismatch")
	}
	if saved.Alias != c.Entry.Alias || saved.Status != c.Entry.Status ||
		len(saved.RetiredPeers) != 1 || saved.RetiredPeers[0] != old.PID.String() ||
		!validRetiredPeers(saved.RetiredPeers, next.PID) || contactStorageID(saved, next) != c.historyID() {
		t.Fatal("restart metadata invalid")
	}
	// Reopen the archives using the persisted metadata, as startup does.
	activeID := contactStorageID(saved, next)
	activeMessages, err := h.load(activeID)
	if err != nil || len(activeMessages) != 0 {
		t.Fatalf("restart active history not empty: %v", err)
	}
	activeQ, err := openOutbox(h, activeID)
	if err != nil || len(activeQ.records) != 0 {
		t.Fatalf("restart active queue not empty: %v", err)
	}
	activeI, err := openInbox(h, activeID)
	if err != nil || len(activeI.state.Seen) != 0 || len(activeI.state.Recent) != 0 {
		t.Fatalf("restart active inbox not empty: %v", err)
	}
	legacyMessages, err := h.load(wallet)
	if err != nil || len(legacyMessages) != 1 || legacyMessages[0] != msgs[0] {
		t.Fatalf("restart legacy history mismatch: %v", err)
	}
	legacyQ, err := openOutbox(h, wallet)
	if err != nil || len(legacyQ.records) != 2 || legacyQ.records[0] != q.records[0] || legacyQ.records[1] != q.records[1] {
		t.Fatalf("restart legacy queue mismatch: %v", err)
	}
	legacyI, err := openInbox(h, wallet)
	if err != nil || len(legacyI.state.Seen) != 1 || len(legacyI.state.Recent) != 1 || legacyI.state.Recent[0].Text != "legacy received" || legacyI.state.Seen["aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"] != digest("legacy received") {
		t.Fatalf("restart legacy inbox mismatch: %v", err)
	}
	if err = c.outbox.enqueue("new device only"); err != nil {
		t.Fatal(err)
	}
	nextPath := c.outbox.path()
	originals[nextPath], err = os.ReadFile(nextPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.applyVerifiedRotation(c, third, next.Digest, third.Digest); err != nil {
		t.Fatal(err)
	}
	if len(c.Entry.RetiredPeers) != 2 || len(c.outbox.records) != 0 {
		t.Fatal("second rotation did not isolate queue")
	}
	// Fresh timestamp cannot reactivate a retired peer.
	reactivation := makeCert(now)
	reactivation.PID = old.PID
	reactivation.Identity.Peer = old.PID.String()
	if err = a.applyVerifiedRotation(c, reactivation, third.Digest, reactivation.Digest); err == nil {
		t.Fatal("retired peer accepted")
	}
	for p, b := range originals {
		after, e := os.ReadFile(p)
		if e != nil || !bytes.Equal(b, after) {
			t.Fatal("previous encrypted archive modified")
		}
	}
	if q.records[0].Status != outboxInFlight || q.records[1].Status != outboxPending {
		t.Fatal("legacy queue modified")
	}
}
