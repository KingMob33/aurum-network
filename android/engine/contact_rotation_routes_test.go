package engine

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

type rotationRoundTrip func(*http.Request) (*http.Response, error)

func (f rotationRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRotationConfirmationRoutes(t *testing.T) {
	priv, e := secp.GeneratePrivateKey()
	if e != nil {
		t.Fatal(e)
	}
	defer priv.Zero()
	own, e := secp.GeneratePrivateKey()
	if e != nil {
		t.Fatal(e)
	}
	defer own.Zero()
	now := time.Now().Unix()
	old := refreshTestCert(t, priv, refreshTestPeer(t), now-120)
	next := refreshTestCert(t, priv, refreshTestPeer(t), now-60)
	changed := refreshTestCert(t, priv, refreshTestPeer(t), now-30)
	h, e := newChatHistory(t.TempDir(), "route-test", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if e != nil {
		t.Fatal(e)
	}
	a := &App{dir: t.TempDir(), contacts: map[string]*Contact{}, own: refreshTestCert(t, own, refreshTestPeer(t), now-120), history: h}
	if e = a.install(Entry{Alias: "test", Certificate: old.Raw}, true); e != nil {
		t.Fatal(e)
	}
	c := a.get(old.Identity.Wallet)
	if e = c.outbox.enqueue("old pending"); e != nil {
		t.Fatal(e)
	}
	// install verifies the signed bytes again and creates its own Cert object.
	// Capture the installed pointer rather than comparing it to the fixture.
	installed := c.Cert
	if installed == nil || installed.Digest != old.Digest || installed.PID != old.PID {
		t.Fatal("installed certificate differs from fixture")
	}
	originalQueue := c.outbox
	originalRecords := append([]QueuedMessage(nil), originalQueue.records...)
	contactPath := filepath.Join(a.dir, old.Identity.Wallet+".json")
	originalContact, e := os.ReadFile(contactPath)
	if e != nil {
		t.Fatal(e)
	}
	originalOutbox, e := os.ReadFile(originalQueue.path())
	if e != nil {
		t.Fatal(e)
	}
	assertUnchanged := func() {
		t.Helper()
		if c.Cert != installed || c.Cert.Digest != old.Digest || c.outbox != originalQueue || !reflect.DeepEqual(c.outbox.records, originalRecords) || len(c.Entry.RetiredPeers) != 0 {
			t.Fatal("rejected or preview request modified live contact")
		}
		b, err := os.ReadFile(contactPath)
		if err != nil || !bytes.Equal(b, originalContact) {
			t.Fatal("rejected or preview request modified stored contact", err)
		}
		b, err = os.ReadFile(originalQueue.path())
		if err != nil || !bytes.Equal(b, originalOutbox) {
			t.Fatal("rejected or preview request modified stored outbox", err)
		}
	}
	candidate := next.Raw
	a.directory = &Directory{base: "https://directory.invalid", client: &http.Client{Transport: rotationRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Path != "/v1/identities/"+old.Identity.Wallet {
			t.Fatal("wrong directory request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(candidate))}, nil
	})}}
	handler, e := a.handler(hostName)
	if e != nil {
		t.Fatal(e)
	}
	page := httptest.NewRecorder()
	handler.ServeHTTP(page, httptest.NewRequest("GET", origin+"/", nil))
	match := regexp.MustCompile(`'X-Aurum-Token':'([a-f0-9]{64})'`).FindStringSubmatch(page.Body.String())
	if len(match) != 2 {
		t.Fatal("token not found")
	}
	call := func(path, token string, b interface{}) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(b)
		r := httptest.NewRequest("POST", origin+path, bytes.NewReader(raw))
		r.Header.Set("X-Aurum-Token", token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	request := map[string]string{"wallet": old.Identity.Wallet}
	previewPath := "/contacts/rotation/preview"
	confirmPath := "/contacts/rotation/confirm"
	if w := call(previewPath, "invalid", request); w.Code != 403 {
		t.Fatal("unauthorized preview", w.Code)
	}
	w := call(previewPath, match[1], request)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var review rotationReview
	if json.Unmarshal(w.Body.Bytes(), &review) != nil || review.OldDigest != old.Digest || review.NewDigest != next.Digest || review.OldPeer != old.PID.String() || review.NewPeer != next.PID.String() {
		t.Fatal("bad preview")
	}
	assertUnchanged()
	if w = call(confirmPath, match[1], request); w.Code != 400 {
		t.Fatal("missing approval accepted", w.Code)
	}
	request["old_digest"] = review.OldDigest
	request["new_digest"] = review.NewDigest
	if w = call(confirmPath, "invalid", request); w.Code != 403 {
		t.Fatal("unauthorized confirm", w.Code)
	}
	candidate = changed.Raw
	if w = call(confirmPath, match[1], request); w.Code != 409 {
		t.Fatal("changed candidate accepted", w.Code)
	}
	assertUnchanged()
	candidate = next.Raw
	if w = call(confirmPath, match[1], request); w.Code != 204 {
		t.Fatal(w.Code, w.Body.String())
	}
	if c.Cert.Digest != next.Digest || len(c.outbox.records) != 0 || c.outbox == originalQueue || c.outbox.wallet != next.Identity.Wallet+"/"+next.PID.String() {
		t.Fatal("bad rotation")
	}
	if b, err := os.ReadFile(originalQueue.path()); err != nil || !bytes.Equal(b, originalOutbox) {
		t.Fatal("rotation modified retired outbox", err)
	}
	if w = call(confirmPath, match[1], request); w.Code != 409 {
		t.Fatal("repeated approval accepted", w.Code)
	}
	stale := map[string]string{"wallet": old.Identity.Wallet, "peer_id": old.PID.String(), "text": "stale draft", "id": strings.Repeat("0", 32)}
	for _, p := range []string{"/send", "/history/clear", "/outbox/discard"} {
		if w = call(p, match[1], stale); w.Code != 409 {
			t.Fatal("stale action accepted", p, w.Code, w.Body.String())
		}
	}
	if w = call("/send", match[1], map[string]string{"wallet": old.Identity.Wallet, "text": "missing peer"}); w.Code != 409 {
		t.Fatal("missing peer accepted", w.Code)
	}
	stale["peer_id"] = next.PID.String()
	stale["text"] = "new message"
	if w = call("/send", match[1], stale); w.Code != 204 || len(c.outbox.records) != 1 || c.outbox.records[0].Text != "new message" {
		t.Fatal("new send failed", w.Code, w.Body.String())
	}
}
