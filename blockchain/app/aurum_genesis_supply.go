package app

import (
	"encoding/json"
	"fmt"
	"strings"

	sdkmath "cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/codec"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
)

// ValidateAurumGenesisSupply applies the runtime native supply cap
// to offline genesis validation.
func ValidateAurumGenesisSupply(
	cdc codec.JSONCodec,
	state map[string]json.RawMessage,
) error {

	raw := state[banktypes.ModuleName]

	if strings.TrimSpace(string(raw)) == "" ||
		strings.TrimSpace(string(raw)) == "null" {
		return fmt.Errorf("AURUM_GENESIS_BANK_MISSING")
	}

	var bankState banktypes.GenesisState

	if err := cdc.UnmarshalJSON(raw, &bankState); err != nil {
		return fmt.Errorf("invalid bank genesis: %w", err)
	}

	if err := bankState.Validate(); err != nil {
		return err
	}

	total := sdkmath.ZeroInt()

	for _, balance := range bankState.Balances {
		total = total.Add(
			balance.Coins.AmountOf(AurumDenom),
		)
	}

	// The same function used by InitChain and the monetary engine.
	return checkAurumSupply(total)
}
