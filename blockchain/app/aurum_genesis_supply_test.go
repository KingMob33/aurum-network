package app

import (
	"bytes"
	"encoding/json"
	"testing"

	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"

	"github.com/stretchr/testify/require"
)

func TestAurumGenesisSupplyCLI(t *testing.T) {

	cdc := moduletestutil.MakeTestEncodingConfig().Codec

	cases := []struct {
		name      string
		balances  []int64
		declared  int64
		wantError string
	}{
		{
			"below_cap",
			[]int64{AurumMaxSupply - 1},
			AurumMaxSupply - 1,
			"",
		},
		{
			"exact_cap",
			[]int64{AurumMaxSupply},
			AurumMaxSupply,
			"",
		},
		{
			"above_cap_one_unit",
			[]int64{AurumMaxSupply + 1},
			AurumMaxSupply + 1,
			"AURUM supply violation",
		},
		{
			"above_cap_without_declared_supply",
			[]int64{AurumMaxSupply + 1},
			0,
			"AURUM supply violation",
		},
		{
			"above_cap_split_accounts",
			[]int64{AurumMaxSupply, 1},
			0,
			"AURUM supply violation",
		},
		{
			"exact_cap_split_accounts",
			[]int64{AurumMaxSupply - 1, 1},
			AurumMaxSupply,
			"",
		},
		{
			"false_declared_supply",
			[]int64{AurumMaxSupply + 1},
			AurumMaxSupply,
			"genesis supply is incorrect",
		},
		{
			"empty_bank",
			nil,
			0,
			"",
		},
	}

	for _, tc := range cases {

		t.Run(tc.name, func(t *testing.T) {

			gs := banktypes.DefaultGenesisState()

			for i, amount := range tc.balances {

				addr := sdk.AccAddress(
					bytes.Repeat([]byte{byte(i + 1)}, 20),
				).String()

				gs.Balances = append(
					gs.Balances,
					banktypes.Balance{
						Address: addr,
						Coins: sdk.NewCoins(
							sdk.NewInt64Coin(AurumDenom, amount),
						),
					},
				)
			}

			if tc.declared > 0 {

				gs.Supply = sdk.NewCoins(
					sdk.NewInt64Coin(
						AurumDenom,
						tc.declared,
					),
				)
			}

			state := map[string]json.RawMessage{
				banktypes.ModuleName: cdc.MustMarshalJSON(gs),
			}

			err := ValidateAurumGenesisSupply(cdc, state)

			if tc.wantError == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.wantError)
			}
		})
	}

	t.Run("missing_bank", func(t *testing.T) {

		err := ValidateAurumGenesisSupply(
			cdc,
			map[string]json.RawMessage{},
		)

		require.ErrorContains(
			t,
			err,
			"AURUM_GENESIS_BANK_MISSING",
		)
	})

	t.Run("null_bank", func(t *testing.T) {

		err := ValidateAurumGenesisSupply(
			cdc,
			map[string]json.RawMessage{
				banktypes.ModuleName: json.RawMessage("null"),
			},
		)

		require.ErrorContains(
			t,
			err,
			"AURUM_GENESIS_BANK_MISSING",
		)
	})
}
