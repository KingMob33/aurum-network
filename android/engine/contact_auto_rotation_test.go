package engine

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAutomaticRotationPolicy(t *testing.T) {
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
	if c.autoDeviceChangedPeer != next.PID.String() {
		t.Fatal("auto notification missing")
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
