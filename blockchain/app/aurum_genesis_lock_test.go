package app

import (
	"bytes"
	"testing"

	"cosmossdk.io/math"
	storetypes "cosmossdk.io/store/types"

	"github.com/cosmos/cosmos-sdk/codec/address"
	"github.com/cosmos/cosmos-sdk/crypto/keys/ed25519"
	"github.com/cosmos/cosmos-sdk/runtime"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	moduletestutil "github.com/cosmos/cosmos-sdk/types/module/testutil"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	govtypes "github.com/cosmos/cosmos-sdk/x/gov/types"
	stakingkeeper "github.com/cosmos/cosmos-sdk/x/staking/keeper"
	stakingtestutil "github.com/cosmos/cosmos-sdk/x/staking/testutil"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"

	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func testAurumGenesisCase(t *testing.T, self int64, exported bool, reject bool) {

	const aur int64 = 100_000_000

	key := storetypes.NewKVStoreKey(stakingtypes.StoreKey)

	service := runtime.NewKVStoreService(key)

	testCtx := testutil.DefaultContextWithDB(
		t,
		key,
		storetypes.NewTransientStoreKey("aurum_consensus_test"),
	)

	ctx := testCtx.Ctx
	enc := moduletestutil.MakeTestEncodingConfig()

	stakingtypes.RegisterInterfaces(enc.InterfaceRegistry)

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
	params.MaxValidators = 1

	require.NoError(t, keeper.SetParams(ctx, params))

	makeValidator := func(
		id byte,
		total int64,
		own int64,
		status stakingtypes.BondStatus,
	) (stakingtypes.Validator, stakingtypes.Delegation) {

		raw := bytes.Repeat([]byte{id}, 20)

		operator, err := vc.BytesToString(raw)
		require.NoError(t, err)

		owner, err := ac.BytesToString(raw)
		require.NoError(t, err)

		pub := &ed25519.PubKey{
			Key: bytes.Repeat([]byte{id}, 32),
		}

		validator, err := stakingtypes.NewValidator(
			operator,
			pub,
			stakingtypes.NewDescription(
				"genesis-audit", "", "", "", "",
			),
		)

		require.NoError(t, err)

		validator.Tokens = math.NewInt(total * aur)
		validator.DelegatorShares = math.LegacyNewDec(total)
		validator.MinSelfDelegation = math.NewInt(5000 * aur)
		validator.Status = status

		delegation := stakingtypes.NewDelegation(
			owner,
			operator,
			math.LegacyNewDec(own),
		)

		return validator, delegation
	}

	active, activeDel := makeValidator(
		0x11, 6000, self, stakingtypes.Bonded,
	)

	inactive, inactiveDel := makeValidator(
		0x22, 4000, 4000, stakingtypes.Unbonded,
	)

	delegations := []stakingtypes.Delegation{
		activeDel,
		inactiveDel,
	}

	if self < 6000 {
		externalOwner, err := ac.BytesToString(
			bytes.Repeat([]byte{0x55}, 20),
		)
		require.NoError(t, err)

		delegations = append(
			delegations,
			stakingtypes.NewDelegation(
				externalOwner,
				active.GetOperator(),
				math.LegacyNewDec(6000-self),
			),
		)
	}

	power := active.ConsensusPower(
		keeper.PowerReduction(ctx),
	)

	data := &stakingtypes.GenesisState{
		Params: params,
		Validators: []stakingtypes.Validator{
			active,
			inactive,
		},
		Delegations:    delegations,
		LastTotalPower: math.ZeroInt(),
		Exported:       exported,
	}

	if exported {
		data.LastTotalPower = math.NewInt(power)
		data.LastValidatorPowers =
			[]stakingtypes.LastValidatorPower{
				{
					Address: active.GetOperator(),
					Power:   power,
				},
			}
	}

	if reject {

		require.PanicsWithValue(
			t,
			"AURUM_GENESIS_COLLATERAL_LOCK: "+
				active.GetOperator(),
			func() {
				keeper.InitGenesis(ctx, data)
			},
		)

		t.Log("PASS: INVALID GENESIS REJECTED")
		return
	}

	accountKeeper.EXPECT().
		GetModuleAccount(
			gomock.Any(),
			stakingtypes.BondedPoolName,
		).
		Return(bonded).AnyTimes()

	accountKeeper.EXPECT().
		GetModuleAccount(
			gomock.Any(),
			stakingtypes.NotBondedPoolName,
		).
		Return(notBonded).AnyTimes()

	bankKeeper.EXPECT().
		GetAllBalances(
			gomock.Any(),
			bonded.GetAddress(),
		).
		Return(sdk.NewCoins(
			sdk.NewInt64Coin("uaur", 6000*aur),
		)).AnyTimes()

	bankKeeper.EXPECT().
		GetAllBalances(
			gomock.Any(),
			notBonded.GetAddress(),
		).
		Return(sdk.NewCoins(
			sdk.NewInt64Coin("uaur", 4000*aur),
		)).AnyTimes()

	updates := keeper.InitGenesis(ctx, data)

	require.Len(t, updates, 1)
	require.Equal(t, power, updates[0].Power)

	inactiveAddr, err := vc.StringToBytes(
		inactive.GetOperator(),
	)

	require.NoError(t, err)

	stored, err := keeper.GetValidator(
		ctx,
		sdk.ValAddress(inactiveAddr),
	)

	require.NoError(t, err)
	require.True(t, stored.IsUnbonded())
	require.True(t, stored.Tokens.Equal(
		math.NewInt(4000*aur),
	))

	t.Log("PASS: ACTIVE VALIDATOR ACCEPTED")
	t.Log("PASS: INACTIVE VALIDATOR PRESERVED")
}

func TestAurumGenesisLock(t *testing.T) {
	cases := []struct {
		name     string
		self     int64
		exported bool
		reject   bool
	}{
		{"exported_6000", 6000, true, false},
		{"exported_5000", 5000, true, false},
		{"exported_4999", 4999, true, true},
		{"fresh_bonded_4999", 4999, false, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			testAurumGenesisCase(
				t,
				tc.self,
				tc.exported,
				tc.reject,
			)
		})
	}
}
