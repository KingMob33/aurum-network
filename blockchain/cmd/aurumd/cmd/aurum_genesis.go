package cmd

import (
	"github.com/spf13/cobra"

	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/types/module"
	genutilcli "github.com/cosmos/cosmos-sdk/x/genutil/client/cli"

	"aurum/app"
)

func aurumGenesisCommands(
	txConfig client.TxConfig,
	basicManager module.BasicManager,
	defaultNodeHome string,
) *cobra.Command {

	genesis := genutilcli.Commands(
		txConfig,
		basicManager,
		defaultNodeHome,
	)

	for _, child := range genesis.Commands() {

		if child.Name() == "validate" {

			validated := genutilcli.ValidateGenesisCmdWithCheck(
				basicManager,
				app.ValidateAurumPublicAlphaGenesis,
			)

			// Preserve the existing command, flags and aliases.
			child.RunE = validated.RunE

			return genesis
		}
	}

	panic("AURUM_GENESIS_VALIDATION_COMMAND_MISSING")
}
