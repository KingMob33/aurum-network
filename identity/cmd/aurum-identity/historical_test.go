package main

import (
	"github.com/cosmos/cosmos-sdk/crypto/keys/secp256k1"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"strings"
	"testing"
)

func TestHistoricalVerification(t *testing.T) {
	sdk.GetConfig().SetBech32PrefixForAccount("aur", "aurpub")
	now := int64(1796153048)
	priv := secp256k1.GenPrivKey()
	pub := priv.PubKey()
	makeCert := func(issued, expires int64) Certificate {
		id := Identity{Version: 1, Network: chain, Genesis: genesis,
			Wallet:   sdk.AccAddress(pub.Address()).String(),
			PeerID:   "12D3KooWKaQ6TV6PSikhm9katmxbnsvB4Lw1eDmPSSxgfcZWrLFF",
			IssuedAt: issued, ExpiresAt: expires, Nonce: strings.Repeat("ab", 32)}
		sig, err := priv.Sign(signBytes(id))
		if err != nil {
			t.Fatal(err)
		}
		return Certificate{Identity: id, PublicKey: pub.Bytes(), Signature: sig}
	}
	expired := makeCert(now-86400, now-1)
	if verifyAt(expired, now, false) == nil {
		t.Fatal("expired accepted as current")
	}
	if err := verifyAt(expired, now, true); err != nil {
		t.Fatal(err)
	}
	t.Log("EXPIRED SIGNED IDENTITY: historical only")
	active := makeCert(now-1, now+86400)
	if err := verifyAt(active, now, false); err != nil {
		t.Fatal(err)
	}
	if err := verifyAt(active, now, true); err != nil {
		t.Fatal(err)
	}
	bad := expired
	bad.Signature = append([]byte(nil), expired.Signature...)
	bad.Signature[0] ^= 1
	if verifyAt(bad, now, true) == nil {
		t.Fatal("bad signature accepted")
	}
	bad = expired
	bad.Identity.Wallet = "aur1invalid"
	if verifyAt(bad, now, true) == nil {
		t.Fatal("changed wallet accepted")
	}
	future := makeCert(now+61, now+86400)
	if verifyAt(future, now, true) == nil {
		t.Fatal("future certificate accepted")
	}
	long := makeCert(now-40*86400, now-1)
	if verifyAt(long, now, true) == nil {
		t.Fatal("excess duration accepted")
	}
	inverted := makeCert(now-5, now-10)
	if verifyAt(inverted, now, true) == nil {
		t.Fatal("inverted dates accepted")
	}
	t.Log("SIGNATURE, WALLET, FUTURE AND LIFETIME REJECTIONS: PASS")
}
