package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
	"golang.org/x/crypto/ripemd160"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"testing"
	"time"
)

type rotationTestIdentity struct {
	Version   int    `json:"version"`
	Network   string `json:"network"`
	Genesis   string `json:"genesis"`
	Wallet    string `json:"wallet"`
	PeerID    string `json:"peer_id"`
	IssuedAt  int64  `json:"issued_at"`
	ExpiresAt int64  `json:"expires_at"`
	Nonce     string `json:"nonce"`
}
type rotationTestCertificate struct {
	Identity  rotationTestIdentity `json:"identity"`
	PublicKey []byte               `json:"public_key"`
	Signature []byte               `json:"signature"`
}

func rotationTestWallet(pub []byte) string {
	h := sha256.Sum256(pub)
	r := ripemd160.New()
	r.Write(h[:])
	raw := r.Sum(nil)
	data := make([]byte, 0, 32)
	var acc uint32
	var bits uint
	for _, b := range raw {
		acc = (acc << 8) | uint32(b)
		bits += 8
		for bits >= 5 {
			bits -= 5
			data = append(data, byte((acc>>bits)&31))
		}
	}
	if bits > 0 {
		data = append(data, byte((acc<<(5-bits))&31))
	}
	const alphabet = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"
	hrp := "aur"
	vals := []byte{}
	for _, c := range []byte(hrp) {
		vals = append(vals, c>>5)
	}
	vals = append(vals, 0)
	for _, c := range []byte(hrp) {
		vals = append(vals, c&31)
	}
	vals = append(vals, data...)
	vals = append(vals, 0, 0, 0, 0, 0, 0)
	chk := uint32(1)
	gen := [5]uint32{0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3}
	for _, v := range vals {
		top := chk >> 25
		chk = ((chk & 0x1ffffff) << 5) ^ uint32(v)
		for i, g := range gen {
			if (top>>i)&1 == 1 {
				chk ^= g
			}
		}
	}
	chk ^= 1
	for i := 0; i < 6; i++ {
		data = append(data, byte((chk>>uint(5*(5-i)))&31))
	}
	out := hrp + "1"
	for _, v := range data {
		out += string(alphabet[v])
	}
	return out
}

func TestWindowsRotationHTTP(t *testing.T) {
	signer := os.Getenv("AURUM_ROTATION_TEST_SIGNER")
	if signer == "" {
		t.Skip("Set AURUM_ROTATION_TEST_SIGNER to freshly built identity verifier")
	}
	priv, err := secp.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	defer priv.Zero()
	pub := priv.PubKey().SerializeCompressed()
	wallet := rotationTestWallet(pub)
	now := time.Now().Unix()
	makeCert := func(issued int64) []byte {
		key, _, e := crypto.GenerateEd25519Key(rand.Reader)
		if e != nil {
			t.Fatal(e)
		}
		pid, e := peer.IDFromPrivateKey(key)
		if e != nil {
			t.Fatal(e)
		}
		nonce := make([]byte, 32)
		if _, e = rand.Read(nonce); e != nil {
			t.Fatal(e)
		}
		id := rotationTestIdentity{1, chain, genesis, wallet, pid.String(), issued, issued + 2592000, hex.EncodeToString(nonce)}
		data, _ := json.Marshal(id)
		hash := sha256.Sum256(append([]byte("AURUM-CHAT-IDENTITY-V1\n"), data...))
		sig := ecdsa.SignCompact(priv, hash[:], true)
		raw, e := json.Marshal(rotationTestCertificate{id, pub, sig[1:]})
		if e != nil {
			t.Fatal(e)
		}
		return raw
	}
	oldRaw, nextRaw := makeCert(now-120), makeCert(now-60)
	old, err := verified(oldRaw, signer)
	if err != nil {
		t.Fatal(err)
	}
	next, err := verified(nextRaw, signer)
	if err != nil {
		t.Fatal(err)
	}
	remote := nextRaw
	var remoteMu sync.Mutex
	setRemote := func(raw []byte) { remoteMu.Lock(); defer remoteMu.Unlock(); remote = raw }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/identities/"+wallet {
			http.Error(w, "invalid", 400)
			return
		}
		remoteMu.Lock()
		defer remoteMu.Unlock()
		w.Write(remote)
	}))
	defer srv.Close()
	h, err := openHistory(t.TempDir(), "rotation-http", testProtect, testUnprotect, replaceWindows)
	if err != nil {
		t.Fatal(err)
	}
	a := &App{dir: t.TempDir(), own: &Cert{Expiry: time.Now().Add(time.Hour)}, contacts: map[string]*Contact{}, history: h, signer: signer, directory: &Directory{base: srv.URL, client: srv.Client()}}
	if err = a.install(Entry{Alias: "test contact", Certificate: oldRaw}, true); err != nil {
		t.Fatal(err)
	}
	c := a.get(wallet)
	if err = c.outbox.enqueue("old pending"); err != nil {
		t.Fatal(err)
	}
	oldQueue := c.outbox.path()
	before, err := os.ReadFile(oldQueue)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(a.dir, wallet+".json")
	disk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := a.handler("127.0.0.1:18768")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "http://127.0.0.1:18768/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	m := regexp.MustCompile(`'X-Aurum-Token':'([0-9a-f]{64})'`).FindStringSubmatch(rec.Body.String())
	if len(m) != 2 {
		t.Fatal("missing token")
	}
	post := func(route string, body any, token string, want int) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest("POST", "http://127.0.0.1:18768"+route, bytes.NewReader(raw))
		req.Header.Set("X-Aurum-Token", token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s status %d want %d: %s", route, rec.Code, want, rec.Body.String())
		}
		return rec
	}
	preview := map[string]string{"wallet": wallet}
	post("/contacts/rotation/preview", preview, "wrong", 403)
	rec = post("/contacts/rotation/preview", preview, m[1], 200)
	var v rotationReview
	if err = json.Unmarshal(rec.Body.Bytes(), &v); err != nil || v.OldDigest != old.Digest || v.NewDigest != next.Digest {
		t.Fatal("wrong review", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(disk, after) || c.Cert.Digest != old.Digest {
		t.Fatal("preview changed contact")
	}
	approval := map[string]string{"wallet": wallet, "old_digest": v.OldDigest, "new_digest": v.NewDigest}
	setRemote(makeCert(now - 30))
	post("/contacts/rotation/confirm", approval, m[1], 409)
	setRemote(nextRaw)
	post("/contacts/rotation/confirm", approval, m[1], 204)
	if c.Cert.Digest != next.Digest || len(c.outbox.records) != 0 {
		t.Fatal("rotation failed")
	}
	stale := map[string]string{"wallet": wallet, "peer_id": old.PID.String(), "text": "stale"}
	post("/send", stale, m[1], 400)
	post("/history/clear", stale, m[1], 409)
	rec = post("/contacts/rotation/archive", stale, m[1], 200)
	if !bytes.Contains(rec.Body.Bytes(), []byte("old pending")) {
		t.Fatal("old queue not visible")
	}
	stale["peer_id"] = next.PID.String()
	post("/contacts/rotation/archive", stale, m[1], 404)
	post("/send", stale, m[1], 204)
	after, err = os.ReadFile(oldQueue)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("old queue modified")
	}
	var stored Entry
	after, err = os.ReadFile(path)
	if err != nil || json.Unmarshal(after, &stored) != nil {
		t.Fatal("restart contact invalid")
	}
	a2 := &App{dir: a.dir, own: a.own, contacts: map[string]*Contact{}, history: h, signer: signer}
	if err = a2.install(stored, false); err != nil {
		t.Fatal(err)
	}
	if a2.get(wallet).Cert.Digest != next.Digest || len(a2.get(wallet).outbox.records) != 1 {
		t.Fatal("restart storage incorrect")
	}
}
