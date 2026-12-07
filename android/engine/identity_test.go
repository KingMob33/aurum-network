package engine

import (
	"crypto/rand"
	"encoding/json"
	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
	"testing"
)

func TestIdentity(t *testing.T) {
	k, _, e := crypto.GenerateEd25519Key(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	pid, e := peer.IDFromPrivateKey(k)
	if e != nil {
		t.Fatal(e)
	}
	p, e := secp.GeneratePrivateKey()
	if e != nil {
		t.Fatal(e)
	}
	defer p.Zero()
	raw, e := newCertificate(p, pid)
	if e != nil {
		t.Fatal(e)
	}
	c, e := verified(raw)
	if e != nil || c.PID != pid {
		t.Fatalf("verification failed: %v", e)
	}
	var cert certificate
	if e = json.Unmarshal(raw, &cert); e != nil {
		t.Fatal(e)
	}
	cert.Signature[0] ^= 1
	bad, _ := json.Marshal(cert)
	if verifyIdentity(bad) == nil {
		t.Fatal("tampered signature accepted")
	}
}
func TestPersistence(t *testing.T) {
	d := t.TempDir()
	_, a, e := loadOrCreate(d, testMnemonic)
	if e != nil {
		t.Fatal(e)
	}
	_, b, e := loadOrCreate(d, testMnemonic)
	if e != nil || string(a) != string(b) {
		t.Fatal("identity changed")
	}
}
