package main

import (
	"testing"

	engine "aurum.local/chat-p2p"
)

func TestStakePolicy(t *testing.T) {

	mnemonic, err := engine.NewMnemonic()

	if err != nil {
		t.Fatal(err)
	}

	from, err := engine.WalletAddress(mnemonic)

	if err != nil {
		t.Fatal(err)
	}

	src := "aurvaloper1248r6qpvr6u497lfqrwk4va8d9vlhq40huwjg7"
	dst := "aurvaloper12tpvvedg0vwdj9usklrs5fak3kalrl467ty8y9"

	jailed := false

	s := stakingSnapshot{
		WithdrawAddress: from,

		Validators: []validatorRow{
			{
				Address: src,
				Status:  "BOND_STATUS_BONDED",
				Jailed:  &jailed,
			},
			{
				Address: dst,
				Status:  "BOND_STATUS_BONDED",
				Jailed:  &jailed,
			},
		},

		Delegations: []stakeRow{
			{Validator: src, Amount: "5000000"},
		},

		Rewards: []stakeRow{
			{Validator: src, Amount: "1000.25"},
		},
	}

	for _, op := range []string{
		"delegate", "undelegate", "redelegate", "claim",
	} {

		destination := ""
		units := uint64(1000000)

		if op == "redelegate" {
			destination = dst
		}

		if op == "claim" {
			units = 0
		}

		if err := stakePolicy(
			s, op, from, src, destination,
			units, 10000000,
		); err != nil {
			t.Fatal(op, err)
		}
	}

	if err := stakePolicy(
		s, "undelegate", from, src, "",
		6000000, 10000000,
	); err == nil {
		t.Fatal("Excess undelegation accepted")
	}

	if err := stakePolicy(
		s, "delegate", from, src, "",
		10000000, 10000000,
	); err == nil {
		t.Fatal("Fee omitted from balance validation")
	}

	if validStakeIntent(
		"redelegate", from, src, src, 100,
	) {
		t.Fatal("Same-validator redelegation accepted")
	}

	if validStakeIntent(
		"claim", from, src, "", 100,
	) {
		t.Fatal("Invalid claim amount accepted")
	}

	s.WithdrawAddress = ""

	if err := stakePolicy(
		s, "claim", from, src, "",
		0, 10000000,
	); err == nil {
		t.Fatal("Unsafe withdrawal address accepted")
	}
}

func TestStakeJournal(t *testing.T) {

	mnemonic, err := engine.NewMnemonic()

	if err != nil {
		t.Fatal(err)
	}

	from, err := engine.WalletAddress(mnemonic)

	if err != nil {
		t.Fatal(err)
	}

	p := pendingTransfer{
		From:      from,
		Hash:      "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		Operation: "delegate",
		Validator: "aurvaloper1248r6qpvr6u497lfqrwk4va8d9vlhq40huwjg7",
		Amount:    "5000000",
		Timeout:   "99999",
	}

	dir := t.TempDir()

	if err := savePending(dir, p); err != nil {
		t.Fatal(err)
	}

	got, err := loadPending(dir, p.From)

	if err != nil || got != p {
		t.Fatal("Staking journal recovery failed")
	}

	if err := savePending(dir, p); err == nil {
		t.Fatal("Duplicate journal accepted")
	}
}
