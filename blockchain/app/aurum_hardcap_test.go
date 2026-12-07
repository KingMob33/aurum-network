package app

import (
	"context"
	"strings"
	"testing"

	sdkmath "cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	bankkeeper "github.com/cosmos/cosmos-sdk/x/bank/keeper"
)

func TestAurumMintDisabled(t *testing.T) {

	var keeper bankkeeper.BaseKeeper

	modules := []string{
		"mint",
		"transfer",
		"gov",
		"staking",
		"unknown",
	}

	denoms := []string{
		"uaur",
		"token",
	}

	for _, module := range modules {
		for _, denom := range denoms {

			coins := sdk.NewCoins(
				sdk.NewCoin(
					denom,
					sdkmath.NewInt(100000000),
				),
			)

			err := keeper.MintCoins(
				context.Background(),
				module,
				coins,
			)

			if err == nil {
				t.Fatalf(
					"Mint unexpectedly allowed: %s %s",
					module, denom,
				)
			}

			if !strings.Contains(
				err.Error(),
				"AURUM_MINT_DISABLED",
			) {
				t.Fatal(err)
			}

			t.Logf(
				"MINT BLOCKED: %s %s",
				module, denom,
			)
		}
	}
}
