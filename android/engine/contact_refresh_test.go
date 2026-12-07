package engine

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func refreshTestCert(t *testing.T, priv *secp.PrivateKey, pid peer.ID, issued int64) *Cert {
	t.Helper()
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		t.Fatal(err)
	}
	pub := priv.PubKey().SerializeCompressed()
	id := identity{1, chain, genesis, walletAddress(pub), pid.String(), issued, issued + 86400*30, hex.EncodeToString(nonce)}
	hash := signHash(id)
	sig := ecdsa.SignCompact(priv, hash[:], true)
	raw, err := json.Marshal(certificate{id, pub, sig[1:]})
	if err != nil {
		t.Fatal(err)
	}
	c, err := verified(raw)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
func refreshTestPeer(t *testing.T) peer.ID {
	t.Helper()
	key, _, err := crypto.GenerateEd25519Key(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := peer.IDFromPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pid
}
func TestContactCertificateRenewal(t *testing.T) {
	priv, err := secp.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	defer priv.Zero()
	pid := refreshTestPeer(t)
	now := time.Now().Unix()
	old := refreshTestCert(t, priv, pid, now-120)
	next := refreshTestCert(t, priv, pid, now-60)
	a := &App{dir: t.TempDir()}
	c := &Contact{Cert: old, Entry: Entry{Alias: "original alias", Certificate: old.Raw}, messages: []Message{{"in", "test history", ""}}}
	raw, _ := json.Marshal(c.Entry)
	path := filepath.Join(a.dir, old.Identity.Wallet+".json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	updated, err := a.applyContactCertificate(c, next)
	if err != nil || !updated {
		t.Fatalf("renewal failed: %v", err)
	}
	disk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var e Entry
	if err = json.Unmarshal(disk, &e); err != nil {
		t.Fatal(err)
	}
	saved, err := verified(e.Certificate)
	if err != nil || saved.Digest != next.Digest || e.Alias != "original alias" || len(c.messages) != 1 || c.historyID() != old.Identity.Wallet+"/"+pid.String() {
		t.Fatal("renewal did not preserve identity, alias and history")
	}
	if updated, err = a.applyContactCertificate(c, next); err != nil || updated {
		t.Fatal("same certificate must be a no-op")
	}
	if _, err = a.applyContactCertificate(c, old); err == nil {
		t.Fatal("rollback accepted")
	}
	conflict := refreshTestCert(t, priv, pid, now-60)
	if _, err = a.applyContactCertificate(c, conflict); err == nil {
		t.Fatal("equal timestamp conflict accepted")
	}
	rotated := refreshTestCert(t, priv, refreshTestPeer(t), now-30)
	if _, err = a.applyContactCertificate(c, rotated); err == nil {
		t.Fatal("peer rotation accepted")
	}
	other, err := secp.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	defer other.Zero()
	if _, err = a.applyContactCertificate(c, refreshTestCert(t, other, pid, now-30)); err == nil {
		t.Fatal("wallet substitution accepted")
	}
	if c.Cert != next {
		t.Fatal("rejected renewal modified current certificate")
	}
	bad := append([]byte(nil), next.Raw...)
	var forged certificate
	if err = json.Unmarshal(bad, &forged); err != nil {
		t.Fatal(err)
	}
	forged.Signature[0] ^= 1
	bad, _ = json.Marshal(forged)
	if _, err = verified(bad); err == nil {
		t.Fatal("bad signature accepted")
	}
	// Persistence failure must not replace the live certificate.
	a.dir = filepath.Join(a.dir, "missing")
	if _, err = a.applyContactCertificate(c, refreshTestCert(t, priv, pid, now-15)); err == nil || c.Cert != next {
		t.Fatal("failed persistence modified live certificate")
	}
}
