package engine

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
)

func TestRetiredArchiveReadOnly(t *testing.T) {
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
	h, err := newChatHistory(t.TempDir(), "archive-test", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	a := &App{dir: t.TempDir(), contacts: map[string]*Contact{}, own: refreshTestCert(t, own, refreshTestPeer(t), now-120), history: h}
	if err = a.install(Entry{Alias: "test", Certificate: old.Raw}, true); err != nil {
		t.Fatal(err)
	}
	c := a.get(old.Identity.Wallet)
	c.add("in", "old legacy")
	if c.historyBlocked {
		t.Fatal("history blocked")
	}
	if err = c.outbox.enqueue("old pending"); err != nil {
		t.Fatal(err)
	}
	if err = c.inbox.accept("00112233445566778899aabbccddeeff", "old receipt"); err != nil {
		t.Fatal(err)
	}
	paths := []string{h.path(c.historyID()), c.outbox.path(), c.inbox.path()}
	if err = a.rotateContactCertificate(c, next.Raw, old.Digest, next.Digest); err != nil {
		t.Fatal(err)
	}
	paths = append(paths, filepath.Join(a.dir, old.Identity.Wallet+".json"))
	before := make(map[string][]byte)
	for _, p := range paths {
		before[p], err = os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
	}
	handler, err := a.handler(hostName)
	if err != nil {
		t.Fatal(err)
	}
	page := httptest.NewRecorder()
	handler.ServeHTTP(page, httptest.NewRequest("GET", origin+"/", nil))
	m := regexp.MustCompile(`'X-Aurum-Token':'([a-f0-9]{64})'`).FindStringSubmatch(page.Body.String())
	if len(m) != 2 {
		t.Fatal("missing token")
	}
	call := func(token, wallet, peer string) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(map[string]string{"wallet": wallet, "peer_id": peer})
		r := httptest.NewRequest("POST", origin+"/contacts/rotation/archive", bytes.NewReader(raw))
		r.Header.Set("X-Aurum-Token", token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if w := call("bad", old.Identity.Wallet, old.PID.String()); w.Code != 403 {
		t.Fatal(w.Code)
	}
	if w := call(m[1], old.Identity.Wallet, next.PID.String()); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := call(m[1], old.Identity.Wallet, refreshTestPeer(t).String()); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := call(m[1], a.own.Identity.Wallet, old.PID.String()); w.Code != 404 {
		t.Fatal(w.Code)
	}
	w := call(m[1], old.Identity.Wallet, old.PID.String())
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var got struct {
		Wallet   string          `json:"wallet"`
		PeerID   string          `json:"peer_id"`
		Messages []Message       `json:"messages"`
		Outbox   []QueuedMessage `json:"outbox"`
	}
	if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Wallet != old.Identity.Wallet || got.PeerID != old.PID.String() || len(got.Messages) != 2 || got.Messages[0].Text != "old legacy" || got.Messages[1].Text != "old receipt" || len(got.Outbox) != 1 || got.Outbox[0].Text != "old pending" || got.Outbox[0].Status != outboxPending {
		t.Fatal("incorrect archive")
	}
	if c.Cert.Digest != next.Digest || len(c.outbox.records) != 0 || c.readyToFlush() {
		t.Fatal("archive altered live contact")
	}
	for p, b := range before {
		after, e := os.ReadFile(p)
		if e != nil || !bytes.Equal(b, after) {
			t.Fatal("archive modified file", p, e)
		}
	}
	// Authenticated storage must fail closed on corruption, never overwrite it.
	damaged := append([]byte(nil), before[paths[1]]...)
	damaged[len(damaged)-1] ^= 1
	if err = os.WriteFile(paths[1], damaged, 0600); err != nil {
		t.Fatal(err)
	}
	if w := call(m[1], old.Identity.Wallet, old.PID.String()); w.Code != 503 {
		t.Fatal(w.Code)
	}
	if after, e := os.ReadFile(paths[1]); e != nil || !bytes.Equal(damaged, after) {
		t.Fatal("corrupted file changed", e)
	}
}
