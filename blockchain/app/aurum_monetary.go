package app

import (
	"fmt"

	sdkmath "cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	mintkeeper "github.com/cosmos/cosmos-sdk/x/mint/keeper"
)

const (
	AurumDenom             = "uaur"
	AurumDecimals          = 8
	AurumMaxSupply   int64 = 100000000000000
	AurumBurnDivisor int64 = 4
)

// Check the maximum native currency supply.
func checkAurumSupply(amount sdkmath.Int) error {
	if amount.IsNegative() ||
		amount.GT(sdkmath.NewInt(AurumMaxSupply)) {
		return fmt.Errorf(
			"AURUM supply violation: %s",
			amount.String(),
		)
	}
	return nil
}

// Burn 25 percent, rounded down to whole units.
func aurumBurnAmount(fees sdkmath.Int) sdkmath.Int {
	return fees.QuoRaw(AurumBurnDivisor)
}

// Replace the standard inflationary mint function.
func (app *App) aurumMintFn(
	ctx sdk.Context,
	k *mintkeeper.Keeper,
) error {

	supply := app.BankKeeper.GetSupply(ctx, AurumDenom)

	if err := checkAurumSupply(supply.Amount); err != nil {
		return err
	}

	minter, err := k.Minter.Get(ctx)
	if err != nil {
		return err
	}

	minter.Inflation = sdkmath.LegacyZeroDec()
	minter.AnnualProvisions = sdkmath.LegacyZeroDec()

	if err := k.Minter.Set(ctx, minter); err != nil {
		return err
	}

	collector := app.AuthKeeper.GetModuleAddress(
		authtypes.FeeCollectorName,
	)

	fees := app.BankKeeper.GetBalance(
		ctx, collector, AurumDenom,
	)

	burn := aurumBurnAmount(fees.Amount)

	if burn.IsPositive() {
		coins := sdk.NewCoins(
			sdk.NewCoin(AurumDenom, burn),
		)

		if err := app.BankKeeper.BurnCoins(
			ctx,
			authtypes.FeeCollectorName,
			coins,
		); err != nil {
			return err
		}

		ctx.EventManager().EmitEvent(
			sdk.NewEvent(
				"aurum_burn",
				sdk.NewAttribute(
					"amount", burn.String(),
				),
				sdk.NewAttribute(
					"denom", AurumDenom,
				),
			),
		)
	}

	// No new coins are minted.
	return app.aurumDistributeReward(ctx)
}
