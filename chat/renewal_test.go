package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
)

func TestContactRenewalPolicy(t *testing.T) {
	now := time.Unix(1796153048, 0)
	duration := 30 * 24 * time.Hour

	pid, err := peer.Decode(
		"12D3KooWKaQ6TV6PSikhm9katmxbnsvB4Lw1eDmPSSxgfcZWrLFF",
	)

	if err != nil {
		t.Fatal(err)
	}

	makeCert := func(issued time.Time) *Cert {
		c := &Cert{}

		c.Identity.Wallet =
			"aur1patpu7xakt0k7zv63wwkjfqp5lrjz5tph28hnz"
		c.Identity.Network = chain
		c.Identity.Genesis = genesis
		c.Identity.Peer = pid.String()
		c.PID = pid
		c.Expiry = issued.Add(duration)

		c.Raw = []byte(fmt.Sprintf(
			`{"identity":{"issued_at":%d}}`,
			issued.Unix(),
		))

		return c
	}

	old := makeCert(now.Add(-24 * time.Hour))
	renewed := makeCert(now)

	if err := checkContactRenewal(old, renewed, now); err != nil {
		t.Fatal(err)
	}

	t.Log("VALID RENEWAL: PASS")

	reject := func(name string, a, b *Cert) {
		t.Helper()

		if err := checkContactRenewal(a, b, now); err == nil {
			t.Fatalf("%s accepted", name)
		}

		t.Log(name + ": PASS")
	}

	reject("OLD CERTIFICATE REJECTED", renewed, old)
	reject("DUPLICATE CERTIFICATE REJECTED", old, old)

	bad := *renewed
	bad.Identity.Wallet = "different-wallet"
	reject("WALLET CHANGE REJECTED", old, &bad)

	bad = *renewed
	bad.PID = peer.ID("different-peer")
	reject("PEER CHANGE REJECTED", old, &bad)

	bad = *renewed
	bad.Identity.Network = "different-network"
	reject("NETWORK CHANGE REJECTED", old, &bad)

	bad = *renewed
	bad.Identity.Genesis = "different-genesis"
	reject("GENESIS CHANGE REJECTED", old, &bad)

	bad = *renewed
	bad.Expiry = now.Add(-time.Second)
	reject("EXPIRED CERTIFICATE REJECTED", old, &bad)

	bad = *renewed
	bad.Expiry = old.Expiry
	reject("NONEXTENDED EXPIRY REJECTED", old, &bad)

	future := makeCert(now.Add(61 * time.Second))
	reject("FUTURE CERTIFICATE REJECTED", old, future)

	bad = *renewed
	bad.Expiry = now.Add(31 * 24 * time.Hour)
	reject("EXCESSIVE DURATION REJECTED", old, &bad)

	bad = *renewed
	bad.Raw = []byte(`{"identity":{}}`)
	reject("MISSING ISSUE DATE REJECTED", old, &bad)

	expired := makeCert(now.Add(-31 * 24 * time.Hour))

	if err := checkContactRenewal(expired, renewed, now); err != nil {
		t.Fatal(err)
	}

	t.Log("RENEWAL AFTER OLD EXPIRY: PASS")
}
