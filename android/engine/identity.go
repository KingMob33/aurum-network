package engine

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
	"golang.org/x/crypto/ripemd160"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

const domain = "AURUM-CHAT-IDENTITY-V1\n"

type identity struct {
	Version   int    `json:"version"`
	Network   string `json:"network"`
	Genesis   string `json:"genesis"`
	Wallet    string `json:"wallet"`
	PeerID    string `json:"peer_id"`
	IssuedAt  int64  `json:"issued_at"`
	ExpiresAt int64  `json:"expires_at"`
	Nonce     string `json:"nonce"`
}
type certificate struct {
	Identity  identity `json:"identity"`
	PublicKey []byte   `json:"public_key"`
	Signature []byte   `json:"signature"`
}

var peerPattern = regexp.MustCompile(`^12D3KooW[1-9A-HJ-NP-Za-km-z]{44}$`)

func signHash(id identity) [32]byte {
	b, _ := json.Marshal(id)
	return sha256.Sum256(append([]byte(domain), b...))
}

// BIP-173 Bech32, using Cosmos' RIPEMD160(SHA256(compressed pubkey)).
func walletAddress(pub []byte) string {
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
func verifyIdentity(raw []byte) error {
	var c certificate
	if err := json.Unmarshal(raw, &c); err != nil {
		return err
	}
	id := c.Identity
	now := time.Now().Unix()
	if id.Version != 1 || id.Network != chain || id.Genesis != genesis || !peerPattern.MatchString(id.PeerID) {
		return errors.New("Wrong identity or network")
	}
	if id.IssuedAt <= 0 || id.IssuedAt > now+60 || id.ExpiresAt <= now || id.ExpiresAt <= id.IssuedAt || id.ExpiresAt-id.IssuedAt > 86400*30 {
		return errors.New("Invalid certificate lifetime")
	}
	nonce, err := hex.DecodeString(id.Nonce)
	if err != nil || len(nonce) != 32 {
		return errors.New("Invalid nonce")
	}
	if len(c.PublicKey) != 33 || len(c.Signature) != 64 || (c.PublicKey[0] != 2 && c.PublicKey[0] != 3) {
		return errors.New("Invalid cryptographic data")
	}
	pub, err := secp.ParsePubKey(c.PublicKey)
	if err != nil || walletAddress(c.PublicKey) != id.Wallet {
		return errors.New("Wallet address mismatch")
	}
	var r, s secp.ModNScalar
	if r.SetByteSlice(c.Signature[:32]) || s.SetByteSlice(c.Signature[32:]) || r.IsZero() || s.IsZero() || s.IsOverHalfOrder() {
		return errors.New("Invalid signature scalar")
	}
	hash := signHash(id)
	if !ecdsa.NewSignature(&r, &s).Verify(hash[:], pub) {
		return errors.New("Invalid wallet signature")
	}
	return nil
}
func newCertificate(priv *secp.PrivateKey, pid peer.ID) ([]byte, error) {
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	now := time.Now()
	pub := priv.PubKey().SerializeCompressed()
	id := identity{1, chain, genesis, walletAddress(pub), pid.String(), now.Unix(), now.Add(30 * 24 * time.Hour).Unix(), hex.EncodeToString(nonce)}
	hash := signHash(id)
	sig := ecdsa.SignCompact(priv, hash[:], true)
	raw, err := json.Marshal(certificate{id, pub, sig[1:]})
	if err != nil {
		return nil, err
	}
	return raw, verifyIdentity(raw)
}

// Only the independent peer key and public certificate are persisted by Go.
func loadOrCreate(dir, mnemonic string) (crypto.PrivKey, []byte, error) {
	priv, err := walletKey(mnemonic)
	if err != nil {
		return nil, nil, err
	}
	defer priv.Zero()
	path := filepath.Join(dir, "peer.key")
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		key, _, e := crypto.GenerateEd25519Key(rand.Reader)
		if e != nil {
			return nil, nil, e
		}
		raw, e = crypto.MarshalPrivateKey(key)
		if e != nil {
			return nil, nil, e
		}
		f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return nil, nil, e
		}
		_, e = f.Write(raw)
		ce := f.Close()
		if e != nil || ce != nil {
			return nil, nil, errors.New("Peer key write failed; do not reset data")
		}
	} else if err != nil {
		return nil, nil, err
	}
	key, err := crypto.UnmarshalPrivateKey(raw)
	if err != nil {
		return nil, nil, err
	}
	pid, err := peer.IDFromPrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	certPath := filepath.Join(dir, "certificate.json")
	cert, err := os.ReadFile(certPath)
	if err == nil {
		var c certificate
		if json.Unmarshal(cert, &c) != nil || c.Identity.Wallet != walletAddress(priv.PubKey().SerializeCompressed()) || c.Identity.PeerID != pid.String() {
			return nil, nil, errors.New("Stored chat identity mismatch")
		}
		if verifyIdentity(cert) == nil && c.Identity.ExpiresAt > time.Now().Add(24*time.Hour).Unix() {
			return key, cert, nil
		}
	} else if !os.IsNotExist(err) {
		return nil, nil, err
	}
	cert, err = newCertificate(priv, pid)
	if err != nil {
		return nil, nil, err
	}
	if err = os.WriteFile(certPath+".tmp", cert, 0600); err != nil {
		return nil, nil, err
	}
	if err = os.Rename(certPath+".tmp", certPath); err != nil {
		return nil, nil, err
	}
	return key, cert, nil
}
