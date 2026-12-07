package app

import (
	"bytes"
	"testing"

	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/codec/address"
	"github.com/cosmos/cosmos-sdk/runtime"
	"github.com/cosmos/cosmos-sdk/testutil"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	stakingkeeper "github.com/cosmos/cosmos-sdk/x/staking/keeper"
	stakingtestutil "github.com/cosmos/cosmos-sdk/x/staking/testutil"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestAurumCollateralMaintenance(t *testing.T) {

	const aur int64 = 100_000_000

	cases := []struct {
		name        string
		tokens      int64
		totalShares int64
		selfShares  int64
		minimum     int64
		missing     bool
		eligible    bool
	}{
		{
			"exact_minimum",
			5000 * aur, 5000, 5000, 5000 * aur,
			false, true,
		},
		{
			"above_minimum",
			6000 * aur, 6000, 6000, 5000 * aur,
			false, true,
		},
		{
			"one_uaur_below",
			5000*aur - 1, 5000, 5000, 5000 * aur,
			false, false,
		},
		{
			"external_delegations",
			24000 * aur, 24000, 4000, 5000 * aur,
			false, false,
		},
		{
			"after_slash",
			9500 * aur, 10000, 5000, 5000 * aur,
			false, false,
		},
		{
			"missing_self_delegation",
			20000 * aur, 20000, 0, 5000 * aur,
			true, false,
		},
		{
			"legacy_low_minimum",
			4000 * aur, 4000, 4000, 1,
			false, false,
		},
		{
			"higher_individual_minimum",
			5500 * aur, 5500, 5500, 6000 * aur,
			false, false,
		},
		{
			"restored_collateral",
			5000 * aur, 5000, 5000, 5000 * aur,
			false, true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {

			key := storetypes.NewKVStoreKey(
				stakingtypes.StoreKey,
			)

			service := runtime.NewKVStoreService(key)

			testCtx := testutil.DefaultContextWithDB(
				t,
				key,
				storetypes.NewTransientStoreKey(
					"aurum_collateral_test",
				),
			)

			ctx := testCtx.Ctx
			enc := moduletestutil.MakeTestEncodingConfig()

			ctrl := gomock.NewController(t)

			accountKeeper :=
				stakingtestutil.NewMockAccountKeeper(ctrl)

			bankKeeper :=
				stakingtestutil.NewMockBankKeeper(ctrl)

			bonded := authtypes.NewEmptyModuleAccount(
				stakingtypes.BondedPoolName,
			)

			notBonded := authtypes.NewEmptyModuleAccount(
				stakingtypes.NotBondedPoolName,
			)

			accountKeeper.EXPECT().
				GetModuleAddress(stakingtypes.BondedPoolName).
				Return(bonded.GetAddress()).AnyTimes()

			accountKeeper.EXPECT().
				GetModuleAddress(stakingtypes.NotBondedPoolName).
				Return(notBonded.GetAddress()).AnyTimes()

			ac := address.NewBech32Codec("aur")
			vc := address.NewBech32Codec("aurvaloper")

			accountKeeper.EXPECT().
				AddressCodec().Return(ac).AnyTimes()

			keeper := stakingkeeper.NewKeeper(
				enc.Codec,
				service,
				accountKeeper,
				bankKeeper,
				authtypes.NewModuleAddress(
					govtypes.ModuleName,
				).String(),
				vc,
				address.NewBech32Codec("aurvalcons"),
			)

			params := stakingtypes.DefaultParams()
			params.BondDenom = "uaur"

			require.NoError(
				t,
				keeper.SetParams(ctx, params),
			)

			raw := bytes.Repeat([]byte{0x42}, 20)

			operator, err := vc.BytesToString(raw)
			require.NoError(t, err)

			owner, err := ac.BytesToString(raw)
			require.NoError(t, err)

			validator := stakingtypes.Validator{
				OperatorAddress: operator,
				Tokens:          math.NewInt(tc.tokens),
				DelegatorShares: math.LegacyNewDec(
					tc.totalShares,
				),
				MinSelfDelegation: math.NewInt(
					tc.minimum,
				),
			}

			if !tc.missing {
				delegation := stakingtypes.NewDelegation(
					owner,
					operator,
					math.LegacyNewDec(tc.selfShares),
				)

				require.NoError(
					t,
					keeper.SetDelegation(ctx, delegation),
				)
			}

			eligible, err :=
				keeper.AurumHasMinimumSelfDelegation(
					ctx,
					validator,
				)

			require.NoError(t, err)

			t.Logf(
				"CASE=%s ELIGIBLE=%v EXPECTED=%v",
				tc.name,
				eligible,
				tc.eligible,
			)

			require.Equal(t, tc.eligible, eligible)
		})
	}
}
