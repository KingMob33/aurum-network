package main

import "testing"

func TestPortfolioAmounts(t *testing.T) {

	cases := map[string]string{
		"0":        "0.00000000 AUR",
		"1":        "0.00000001 AUR",
		"20000000": "0.20000000 AUR",
	}

	for input, want := range cases {
		got, err := displayUnits(input)

		if err != nil || got != want {
			t.Fatal("Incorrect token conversion")
		}
	}

	got, err := displayRewards("12345678.999999999999999999")

	if err != nil || got != "0.12345678 AUR" {
		t.Fatal("Incorrect reward truncation")
	}

	for _, bad := range []string{
		"-1", "NaN", "1e999", "",
	} {
		if _, err := displayRewards(bad); err == nil {
			t.Fatal("Invalid reward accepted")
		}
	}
}

func TestPortfolioSnapshot(t *testing.T) {

	h := snapshotHeader{
		Chain:   chain,
		Address: "synthetic-test",
		Height:  "100",
	}

	if _, err := verifySnapshot(
		h, h.Address, 99,
	); err != nil {
		t.Fatal(err)
	}

	if _, err := verifySnapshot(
		h, h.Address, 101,
	); err == nil {
		t.Fatal("Stale snapshot accepted")
	}

	if _, err := verifySnapshot(
		h, "wrong-address", 99,
	); err == nil {
		t.Fatal("Wrong address accepted")
	}

	h.Chain = "wrong-chain"

	if _, err := verifySnapshot(
		h, h.Address, 99,
	); err == nil {
		t.Fatal("Wrong chain accepted")
	}
}
