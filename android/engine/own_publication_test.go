package engine

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestOwnPublicationConditional(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	wallet := "aur1patpu7xakt0k7zv63wwkjfqp5lrjz5tph28hnz"
	makeCert := func(issued time.Time, digest string) *Cert {
		c := &Cert{PID: "test-peer", Digest: digest, Expiry: issued.Add(24 * time.Hour), Raw: []byte(fmt.Sprintf(`{"identity":{"issued_at":%d}}`, issued.Unix()))}
		c.Identity.Wallet = wallet
		c.Identity.Network = chain
		c.Identity.Genesis = genesis
		c.Identity.Peer = c.PID.String()
		c.Identity.Issued = issued.Unix()
		return c
	}
	local, remote := makeCert(now.Add(-time.Hour), "new"), makeCert(now.Add(-2*time.Hour), "old")
	if ownPublicationDecision(local, remote, now) != "update" {
		t.Fatal("renewal refused")
	}
	changed := *remote
	changed.PID = "different-peer"
	if ownPublicationDecision(local, &changed, now) != "device_conflict" {
		t.Fatal("different device accepted")
	}
	if ownPublicationDecision(remote, local, now) != "manual_required" {
		t.Fatal("rollback accepted")
	}
	expired := *remote
	expired.Expiry = now.Add(-time.Second)
	if ownPublicationDecision(local, &expired, now) != "verification_failed" {
		t.Fatal("expired remote accepted")
	}
	if ownPublicationDecision(local, local, now) != "published" {
		t.Fatal("same certificate not recognized")
	}
	puts, gets := 0, 0
	current := remote.Raw
	status := 201
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			gets++
			if current == nil {
				w.WriteHeader(404)
				return
			}
			w.Write(current)
			return
		}
		puts++
		if r.Method != "PUT" || r.URL.Path != "/v1/identities/"+wallet+"/auto-publish" {
			t.Error("legacy or unexpected write")
			w.WriteHeader(500)
			return
		}
		if r.Header.Get("If-Match") != fmt.Sprintf("\"%x\"", sha256.Sum256(current)) {
			t.Error("incorrect raw byte precondition")
			w.WriteHeader(412)
			return
		}
		b, e := io.ReadAll(r.Body)
		if e != nil || string(b) != string(local.Raw) {
			t.Error("incorrect request body")
			w.WriteHeader(400)
			return
		}
		if status == 201 {
			current = local.Raw
		}
		w.WriteHeader(status)
	}))
	defer server.Close()
	a := &App{dir: t.TempDir(), own: local, directory: &Directory{base: server.URL, client: server.Client()}}
	verify := func(b []byte) (*Cert, error) {
		switch string(b) {
		case string(local.Raw):
			return local, nil
		case string(remote.Raw):
			return remote, nil
		default:
			return nil, errors.New("invalid signature")
		}
	}
	if a.syncOwnPublication(verify) != "disabled" || puts != 0 || gets != 0 {
		t.Fatal("default consent not disabled")
	}
	mux := http.NewServeMux()
	a.ownPublicationRoutes(mux, func(w http.ResponseWriter, r *http.Request, m string) bool {
		if r.Header.Get("X-Test") != "ok" {
			w.WriteHeader(403)
			return false
		}
		return r.Method == m
	})
	invoke := func(body, token string) int {
		r := httptest.NewRequest("POST", "/directory/auto-publication-policy", strings.NewReader(body))
		r.Header.Set("X-Test", token)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code
	}
	if invoke(`{"enabled":true}`, "ok") != 400 || invoke(`{"enabled":true,"consent":"`+ownPublicationConsent+`"}`, "") != 403 || a.ownPublicationEnabled() {
		t.Fatal("unauthorized consent")
	}
	if invoke(`{"enabled":true,"consent":"`+ownPublicationConsent+`"}`, "ok") != 204 {
		t.Fatal("enable failed")
	}
	restarted := &App{dir: a.dir, own: local, directory: a.directory}
	if !restarted.ownPublicationEnabled() {
		t.Fatal("consent not persisted")
	}
	if a.syncOwnPublication(verify) != "published" || puts != 1 {
		t.Fatal("conditional renewal failed")
	}
	if a.syncOwnPublication(verify) != "published" || puts != 1 {
		t.Fatal("duplicate write")
	}
	current = remote.Raw
	status = 412
	if a.syncOwnPublication(verify) != "update_rejected" || puts != 2 {
		t.Fatal("conflict fallback or retry")
	}
	status = 404
	if a.syncOwnPublication(verify) != "update_rejected" || puts != 3 {
		t.Fatal("legacy fallback")
	}
	current = nil
	if a.syncOwnPublication(verify) != "manual_required" || puts != 3 {
		t.Fatal("automatic creation")
	}
	current = remote.Raw
	if a.syncOwnPublication(func([]byte) (*Cert, error) { return &changed, nil }) != "device_conflict" || puts != 3 {
		t.Fatal("automatic device replacement")
	}
	if a.syncOwnPublication(func([]byte) (*Cert, error) { return nil, errors.New("invalid signature") }) != "verification_failed" || puts != 3 {
		t.Fatal("invalid certificate accepted")
	}
	if invoke(`{"enabled":false}`, "ok") != 204 || a.ownPublicationEnabled() {
		t.Fatal("disable failed")
	}
	if err := os.WriteFile(a.ownPublicationPath(), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if a.ownPublicationEnabled() {
		t.Fatal("corrupt consent accepted")
	}
	t.Log("CONDITIONAL OWN PUBLICATION, CONSENT AND NO FALLBACK: PASS")
}
