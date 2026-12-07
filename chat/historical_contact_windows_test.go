package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"

	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Public synthetic fixture; expired in 2020. No private key is included.
const historicalFixture = `{"identity":{"version":1,"network":"aurum-devnet-4","genesis":"7aef08fb5d672e3717da99066307a2aabbc2e2998cfbbd0fe587ff7c735f4776","wallet":"aur1cdt4ruqxnjllw3v7wyugdx2gmxwl93m2wwgf6x","peer_id":"12D3KooWFhFbbdQYw9jwKRHmNjkn5qmUe2i1z3bDMzYWFXYXTEoA","issued_at":1577836800,"expires_at":1577923200,"nonce":"abababababababababababababababababababababababababababababababab"},"public_key":"A3fH8u1OJfUl3nnBMMHz8gfiCP9OSiwC/0ta/djPrSG7","signature":"IroCC0VIAssuIEzFR2JiYwaRm0jRjDCFFq/A+jjOqZxta3Wc9U8KM1Pzt7TLkuGoig/xymkcTIiPEn2bhKWSAg=="}`

func TestHistoricalContactIntegration(t *testing.T) {
	signer := os.Getenv("AURUM_TEST_HISTORICAL_SIGNER")
	if signer == "" {
		t.Skip("set AURUM_TEST_HISTORICAL_SIGNER for real signer integration")
	}
	if _, err := verifyCertificate([]byte(historicalFixture), signer, true); err == nil {
		t.Fatal("Devnet certificate accepted")
	}
	t.Log("CROSS-NETWORK REJECTION: PASS")
	legacyTN1 := []byte(`{"identity":{"version":1,"network":"aurum-testnet-1","genesis":"77ab2040ed97a5c2a9aa0e216dd89ae843f3224b8498197536f7b17928e0e250","wallet":"aur1gmke0k98dt2zn8pd2knylz5e49769wxqljvjl5","peer_id":"12D3KooWFhFbbdQYw9jwKRHmNjkn5qmUe2i1z3bDMzYWFXYXTEoA","issued_at":1577836800,"expires_at":1577923200,"nonce":"abababababababababababababababababababababababababababababababab"},"public_key":"Aic+eRTs7xbHL7Fw27igY0TZBRc+lPpb1wyL90JBkdaK","signature":"6JuV6+RNT3G/mMH18neSRRdEOD3rOeAERkveUCaR8Q1lvq2iyGqzcvpcAcgeoRasTaovF333HYWYLRyRgQEWeg=="}`)

	if _, err := verifyCertificate(legacyTN1, signer, true); err == nil {
		t.Fatal("Testnet 1 certificate accepted")
	}

	t.Log("TESTNET 1 CROSS-NETWORK REJECTION: PASS")

	if chain != "aurum-testnet-2" ||
		genesis != "cfc0e1d7630db99a12ea6b6504e541aa0eaf6b51a1213d15685e42e77ca2af45" {
		t.Fatal("Unexpected Testnet 2 configuration")
	}

	priv, err := secp.GeneratePrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	defer priv.Zero()

	pub := priv.PubKey().SerializeCompressed()

	key, _, err := crypto.GenerateEd25519Key(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	pid, err := peer.IDFromPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}

	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		t.Fatal(err)
	}

	id := rotationTestIdentity{
		1,
		chain,
		genesis,
		rotationTestWallet(pub),
		pid.String(),
		1577836800,
		1577923200,
		hex.EncodeToString(nonce),
	}

	data, err := json.Marshal(id)
	if err != nil {
		t.Fatal(err)
	}

	hash := sha256.Sum256(
		append([]byte("AURUM-CHAT-IDENTITY-V1\n"), data...),
	)

	sig := ecdsa.SignCompact(priv, hash[:], true)

	raw, err := json.Marshal(
		rotationTestCertificate{id, pub, sig[1:]},
	)
	if err != nil {
		t.Fatal(err)
	}

	t.Log("SYNTHETIC SIGNED TESTNET 2 CERTIFICATE: GENERATED")

	if _, err := verified(raw, signer); err == nil {
		t.Fatal("expired accepted by normal verifier")
	}
	cert, err := verifyCertificate(raw, signer, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("REAL SIGNER: EXPIRED CERTIFICATE HISTORICAL ONLY: PASS")
	var bad map[string]json.RawMessage
	if err := json.Unmarshal(raw, &bad); err != nil {
		t.Fatal(err)
	}
	bad["signature"] = json.RawMessage(`"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=="`)
	damaged, err := json.Marshal(bad)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifyCertificate(damaged, signer, true); err == nil {
		t.Fatal("bad signature accepted")
	}
	t.Setenv("LOCALAPPDATA", t.TempDir())
	history, unlock, err := initWindowsHistory("synthetic-historical-test")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err = history.save(cert.Identity.Wallet, []Message{{"in", "preserved", "test"}}); err != nil {
		t.Fatal(err)
	}
	a := &App{contacts: map[string]*Contact{}, own: &Cert{Expiry: time.Now().Add(time.Hour)}, signer: signer, dir: t.TempDir(), history: history}
	entry := Entry{Alias: "Historical test", Certificate: raw}
	if err = a.install(entry, true); err == nil {
		t.Fatal("expired new contact accepted")
	}
	data, err = json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(a.dir, cert.Identity.Wallet+".json")
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = a.install(entry, false); err != nil {
		t.Fatal(err)
	}
	c := a.get(cert.Identity.Wallet)
	if c == nil || c.alive() || len(c.messages) != 1 || c.Entry.Alias != entry.Alias {
		t.Fatal("historical contact or messages not preserved")
	}
	if err = c.send("blocked", a.own, cert.PID.String()); err == nil {
		t.Fatal("expired contact sent message")
	}
	if err = a.install(Entry{Alias: "bad", Certificate: damaged}, false); err == nil {
		t.Fatal("tampered historical contact accepted")
	}
	t.Log("STORED EXPIRED CONTACT, HISTORY, STRICT NEW CONTACT AND BAD SIGNATURE: PASS")
}
