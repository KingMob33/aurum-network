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

func TestAurumConsensusLock(t *testing.T) {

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

	good, _ := makeValidator(
		0x11,
		6000,
		6000,
		stakingtypes.Bonded,
		false,
	)

	_, badAddr := makeValidator(
		0x22,
		24000,
		4000,
		stakingtypes.Unbonded,
		false,
	)

	t.Log("CHECK 1: VALIDATOR SET SELECTION")

	updates, err :=
		keeper.ApplyAndReturnValidatorSetUpdates(ctx)

	require.NoError(t, err)
	require.Len(t, updates, 1)

	expectedPower :=
		good.ConsensusPower(keeper.PowerReduction(ctx))

	require.Positive(t, expectedPower)
	require.Equal(t, expectedPower, updates[0].Power)

	bad, err := keeper.GetValidator(ctx, badAddr)
	require.NoError(t, err)
	require.True(t, bad.IsUnbonded())

	t.Log("PASS: HIGHER TOTAL STAKE DOES NOT BYPASS SELF COLLATERAL")

	jailed, jailedAddr := makeValidator(
		0x33,
		4000,
		4000,
		stakingtypes.Unbonded,
		true,
	)

	consAddr, err := jailed.GetConsAddr()
	require.NoError(t, err)

	t.Log("CHECK 2: UNJAIL BELOW MINIMUM")

	err = keeper.Unjail(ctx, consAddr)

	require.Error(t, err)

	require.ErrorIs(
		t,
		err,
		stakingtypes.ErrSelfDelegationBelowMinimum,
	)

	current, err := keeper.GetValidator(ctx, jailedAddr)
	require.NoError(t, err)
	require.True(t, current.Jailed)

	t.Log("PASS: UNJAIL BLOCKED")

	t.Log("CHECK 3: UNJAIL AFTER COLLATERAL RESTORATION")

	current.Tokens = math.NewInt(5000 * aur)

	require.NoError(
		t,
		keeper.SetValidator(ctx, current),
	)

	require.NoError(
		t,
		keeper.Unjail(ctx, consAddr),
	)

	current, err = keeper.GetValidator(ctx, jailedAddr)

	require.NoError(t, err)
	require.False(t, current.Jailed)

	t.Log("PASS: STAKING UNJAIL AFTER RESTORATION")
}
