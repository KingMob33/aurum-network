package app

import (
	sdkmath "cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
)

const (
	AurumRewardPool = "aurum_rewards"

	AurumRewardFund int64 = 50000000000000

	// PUBLIC TESTNET ONLY
	AurumHalvingBlocks int64 = 120960
)

func aurumBlockReward(height int64) int64 {

	// Distribution starts after the first block.
	if height < 2 {
		return 0
	}

	index := height - 2
	epoch := index / AurumHalvingBlocks
	offset := index % AurumHalvingBlocks

	if epoch >= 63 {
		return 0
	}

	budget := AurumRewardFund >> uint(epoch+1)

	reward := budget / AurumHalvingBlocks

	// Distribute indivisible remainder units.
	if offset < budget%AurumHalvingBlocks {
		reward++
	}

	return reward
}

func (app *App) aurumDistributeReward(
	ctx sdk.Context,
) error {

	reward := aurumBlockReward(ctx.BlockHeight())

	if reward <= 0 {
		return nil
	}

	pool := app.AuthKeeper.GetModuleAddress(
		AurumRewardPool,
	)

	balance := app.BankKeeper.GetBalance(
		ctx, pool, AurumDenom,
	).Amount

	amount := sdkmath.NewInt(reward)

	if balance.LT(amount) {
		amount = balance
	}

	if !amount.IsPositive() {
		return nil
	}

	coins := sdk.NewCoins(
		sdk.NewCoin(AurumDenom, amount),
	)

	err := app.BankKeeper.SendCoinsFromModuleToModule(
		ctx,
		AurumRewardPool,
		authtypes.FeeCollectorName,
		coins,
	)

	if err != nil {
		return err
	}

	ctx.EventManager().EmitEvent(
		sdk.NewEvent(
			"aurum_reward",
			sdk.NewAttribute(
				"amount", amount.String(),
			),
			sdk.NewAttribute(
				"denom", AurumDenom,
			),
		),
	)

	return nil
}
