// AURUM added: see VENDOR-MODIFICATIONS.md. Original upstream notices and license terms remain applicable.

// AURUM MODIFICATION NOTICE: This file was added by the AURUM project.
// See VENDOR-MODIFICATIONS.md for provenance.

package keeper

import (
	"context"
	"errors"

	"cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/x/staking/types"
)

const AurumMinSelfDelegation int64 = 500_000_000_000

func (k Keeper) AurumHasMinimumSelfDelegation(
	ctx context.Context,
	validator types.Validator,
) (bool, error) {

	valAddr, err := k.ValidatorAddressCodec().
		StringToBytes(validator.GetOperator())

	if err != nil {
		return false, err
	}

	delegation, err := k.GetDelegation(
		ctx,
		sdk.AccAddress(valAddr),
		sdk.ValAddress(valAddr),
	)

	if errors.Is(err, types.ErrNoDelegation) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	if delegation.Shares.IsNil() ||
		!delegation.Shares.IsPositive() ||
		validator.DelegatorShares.IsNil() ||
		!validator.DelegatorShares.IsPositive() ||
		validator.Tokens.IsNil() ||
		!validator.Tokens.IsPositive() ||
		validator.MinSelfDelegation.IsNil() ||
		!validator.MinSelfDelegation.IsPositive() {
		return false, nil
	}

	if delegation.Shares.GT(validator.DelegatorShares) {
		return false, nil
	}

	minimum := math.NewInt(AurumMinSelfDelegation)

	if validator.MinSelfDelegation.GT(minimum) {
		minimum = validator.MinSelfDelegation
	}

	selfTokens := validator.
		TokensFromShares(delegation.Shares).
		TruncateInt()

	return selfTokens.GTE(minimum), nil
}
