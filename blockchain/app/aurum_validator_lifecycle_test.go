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

func TestAurumValidatorLifecycle(t *testing.T) {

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
	params.MaxValidators = 2

	require.NoError(t, keeper.SetParams(ctx, params))

	makeValidator := func(
		id byte,
		total int64,
		self int64,
		status stakingtypes.BondStatus,
		jailed bool,
	) (stakingtypes.Validator, sdk.ValAddress) {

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
				"audit-validator",
				"",
				"",
				"",
				"",
			),
		)

		require.NoError(t, err)

		validator.Tokens = math.NewInt(total * aur)
		validator.DelegatorShares = math.LegacyNewDec(total)
		validator.MinSelfDelegation = math.NewInt(5000 * aur)
		validator.Status = status
		validator.Jailed = jailed

		require.NoError(
			t,
			keeper.SetValidator(ctx, validator),
		)

		require.NoError(
			t,
			keeper.SetValidatorByConsAddr(ctx, validator),
		)

		delegation := stakingtypes.NewDelegation(
			owner,
			operator,
			math.LegacyNewDec(self),
		)

		require.NoError(
			t,
			keeper.SetDelegation(ctx, delegation),
		)

		require.NoError(
			t,
			keeper.SetValidatorByPowerIndex(ctx, validator),
		)

		return validator, sdk.ValAddress(raw)
	}

	good, goodAddr := makeValidator(
		0x11,
		6000,
		6000,
		stakingtypes.Bonded,
		false,
	)

	survivor, _ := makeValidator(
		0x44,
		18000,
		18000,
		stakingtypes.Bonded,
		false,
	)

	t.Log("CHECK 1: INITIAL VALIDATOR SET")

	updates, err :=
		keeper.ApplyAndReturnValidatorSetUpdates(ctx)

	require.NoError(t, err)
	require.Len(t, updates, 2)

	reduction := keeper.PowerReduction(ctx)

	goodPower := good.ConsensusPower(reduction)
	survivorPower := survivor.ConsensusPower(reduction)

	require.Positive(t, goodPower)
	require.Positive(t, survivorPower)

	totalPower, err := keeper.GetLastTotalPower(ctx)
	require.NoError(t, err)

	require.True(t, totalPower.Equal(
		math.NewInt(goodPower+survivorPower),
	))

	t.Log("PASS: TWO VALIDATORS ACTIVE")

	t.Log("CHECK 2: COLLATERAL REDUCTION")

	ctx = ctx.WithBlockHeight(2)

	current, err :=
		keeper.GetValidator(ctx, goodAddr)

	require.NoError(t, err)

	current, err = keeper.RemoveValidatorTokens(
		ctx,
		current,
		math.NewInt(1100*aur),
	)

	require.NoError(t, err)

	require.True(t, current.Tokens.Equal(
		math.NewInt(4900*aur),
	))

	eligible, err :=
		keeper.AurumHasMinimumSelfDelegation(
			ctx,
			current,
		)

	require.NoError(t, err)
	require.False(t, eligible)

	t.Log("PASS: COLLATERAL BELOW MINIMUM")

	t.Log("CHECK 3: REMOVE FROM VALIDATOR SET")

	bankKeeper.EXPECT().
		SendCoinsFromModuleToModule(
			gomock.Any(),
			stakingtypes.BondedPoolName,
			stakingtypes.NotBondedPoolName,
			sdk.NewCoins(
				sdk.NewInt64Coin("uaur", 4900*aur),
			),
		).
		Return(nil).
		Times(1)

	updates, err =
		keeper.ApplyAndReturnValidatorSetUpdates(ctx)

	require.NoError(t, err)
	require.Len(t, updates, 1)
	require.Zero(t, updates[0].Power)

	current, err =
		keeper.GetValidator(ctx, goodAddr)

	require.NoError(t, err)
	require.True(t, current.IsUnbonding())
	require.False(t, current.Jailed)

	totalPower, err =
		keeper.GetLastTotalPower(ctx)

	require.NoError(t, err)

	require.True(t, totalPower.Equal(
		math.NewInt(survivorPower),
	))

	t.Log("PASS: VALIDATOR REMOVED")
	t.Log("PASS: ZERO POWER UPDATE")
	t.Log("PASS: BONDED TO NOT BONDED TRANSFER REQUEST")
	t.Log("PASS: REMAINING VOTING POWER CORRECT")

	t.Log("CHECK 4: RESTORE COLLATERAL")

	ctx = ctx.WithBlockHeight(3)

	current, addedShares, err :=
		keeper.AddValidatorTokensAndShares(
			ctx,
			current,
			math.NewInt(1100*aur),
		)

	require.NoError(t, err)

	delegation, err := keeper.GetDelegation(
		ctx,
		sdk.AccAddress(goodAddr),
		goodAddr,
	)

	require.NoError(t, err)

	delegation.Shares =
		delegation.Shares.Add(addedShares)

	require.NoError(
		t,
		keeper.SetDelegation(ctx, delegation),
	)

	eligible, err =
		keeper.AurumHasMinimumSelfDelegation(
			ctx,
			current,
		)

	require.NoError(t, err)
	require.True(t, eligible)

	require.True(t, current.Tokens.Equal(
		math.NewInt(6000*aur),
	))

	t.Log("PASS: COLLATERAL RESTORED")

	t.Log("CHECK 5: REJOIN VALIDATOR SET")

	bankKeeper.EXPECT().
		SendCoinsFromModuleToModule(
			gomock.Any(),
			stakingtypes.NotBondedPoolName,
			stakingtypes.BondedPoolName,
			sdk.NewCoins(
				sdk.NewInt64Coin("uaur", 6000*aur),
			),
		).
		Return(nil).
		Times(1)

	updates, err =
		keeper.ApplyAndReturnValidatorSetUpdates(ctx)

	require.NoError(t, err)
	require.Len(t, updates, 1)
	require.Equal(t, goodPower, updates[0].Power)

	current, err =
		keeper.GetValidator(ctx, goodAddr)

	require.NoError(t, err)
	require.True(t, current.IsBonded())

	totalPower, err =
		keeper.GetLastTotalPower(ctx)

	require.NoError(t, err)

	require.True(t, totalPower.Equal(
		math.NewInt(goodPower+survivorPower),
	))

	t.Log("PASS: VALIDATOR REJOINED")
	t.Log("PASS: VOTING POWER RESTORED")
	t.Log("PASS: NOT BONDED TO BONDED TRANSFER REQUEST")
	t.Log("VALIDATOR LIFECYCLE PASS")
}
