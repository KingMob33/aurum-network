package app

import (
	"testing"

	sdkmath "cosmossdk.io/math"
)

func TestAurumBurn(t *testing.T) {
	cases := []struct {
		fees int64
		want int64
	}{
		{0, 0},
		{1, 0},
		{3, 0},
		{4, 1},
		{5, 1},
		{100, 25},
		{10000, 2500},
		{100000000, 25000000},
	}

	for _, c := range cases {
		got := aurumBurnAmount(
			sdkmath.NewInt(c.fees),
		)

		if !got.Equal(sdkmath.NewInt(c.want)) {
			t.Fatalf(
				"fees=%d: burn=%s want=%d",
				c.fees, got.String(), c.want,
			)
		}
	}
}

func TestAurumSupply(t *testing.T) {
	cases := []struct {
		amount int64
		valid  bool
	}{
		{-1, false},
		{0, true},
		{AurumMaxSupply - 1, true},
		{AurumMaxSupply, true},
		{AurumMaxSupply + 1, false},
	}

	for _, c := range cases {
		err := checkAurumSupply(
			sdkmath.NewInt(c.amount),
		)

		if (err == nil) != c.valid {
			t.Fatalf(
				"supply=%d unexpected result",
				c.amount,
			)
		}
	}
}
