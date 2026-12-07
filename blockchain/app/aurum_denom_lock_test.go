package app

import (
	"context"
	"strings"
	"testing"

	stakingkeeper "github.com/cosmos/cosmos-sdk/x/staking/keeper"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

func TestAurumBondDenomLock(t *testing.T) {
	cases := []struct {
		denom string
		valid bool
	}{
		{"uaur", true},
		{"uatom", false},
		{"testtoken", false},
		{"stake", false},
		{"", false},
	}

	for _, tc := range cases {
		t.Run(tc.denom, func(t *testing.T) {
			params := stakingtypes.DefaultParams()
			params.BondDenom = tc.denom

			err := params.Validate()

			t.Logf(
				"DENOM=%q ACCEPTED=%v ERROR=%v",
				tc.denom, err == nil, err,
			)

			if (err == nil) != tc.valid {
				t.Fatalf("unexpected validation result")
			}
		})
	}
}

func TestAurumBondDenomStorageLock(t *testing.T) {
	var keeper stakingkeeper.Keeper

	for _, denom := range []string{
		"uatom",
		"testtoken",
		"stake",
		"",
	} {
		t.Run(denom, func(t *testing.T) {
			params := stakingtypes.DefaultParams()
			params.BondDenom = denom

			err := keeper.SetParams(
				context.Background(),
				params,
			)

			if err == nil ||
				!strings.Contains(
					err.Error(),
					"AURUM_BOND_DENOM_LOCK",
				) {
				t.Fatalf(
					"storage lock failed: %q %v",
					denom, err,
				)
			}

			t.Logf("STORAGE BLOCKED: %q", denom)
		})
	}
}
