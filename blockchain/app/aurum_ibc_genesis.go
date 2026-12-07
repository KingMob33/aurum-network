package app

import (
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/cosmos/cosmos-sdk/codec"
)

const aurumIBCEmptyGenesis = `{"ibc":{"client_genesis":{"clients":[],"clients_consensus":[],"clients_metadata":[],"params":{"allowed_clients":[]},"create_localhost":false,"next_client_sequence":"0"},"connection_genesis":{"connections":[],"client_connection_paths":[],"next_connection_sequence":"0","params":{"max_expected_time_per_block":"30000000000"}},"channel_genesis":{"channels":[],"acknowledgements":[],"commitments":[],"receipts":[],"send_sequences":[],"recv_sequences":[],"ack_sequences":[],"next_channel_sequence":"0"},"client_v2_genesis":{"counterparty_infos":[]},"channel_v2_genesis":{"acknowledgements":[],"commitments":[],"receipts":[],"async_packets":[],"send_sequences":[]}},"transfer":{"port_id":"transfer","denoms":[],"params":{"send_enabled":false,"receive_enabled":false},"total_escrowed":[]},"interchainaccounts":{"controller_genesis_state":{"active_channels":[],"interchain_accounts":[],"ports":[],"params":{"controller_enabled":false}},"host_genesis_state":{"active_channels":[],"interchain_accounts":[],"port":"icahost","params":{"host_enabled":false,"allow_messages":[]}}}}`

func validateAurumIBCGenesis(state map[string]json.RawMessage) error {
	var expected map[string]json.RawMessage
	if err := json.Unmarshal([]byte(aurumIBCEmptyGenesis), &expected); err != nil {
		return err
	}

	for _, name := range []string{"ibc", "transfer", "interchainaccounts"} {
		raw, exists := state[name]
		if !exists {
			return fmt.Errorf("AURUM_IBC_GENESIS_LOCK: missing module %s", name)
		}

		var actual, reference interface{}

		if err := json.Unmarshal(raw, &actual); err != nil {
			return fmt.Errorf("AURUM_IBC_GENESIS_LOCK: invalid module %s", name)
		}

		if err := json.Unmarshal(expected[name], &reference); err != nil {
			return err
		}

		if !reflect.DeepEqual(actual, reference) {
			// IBC creates a canonical internal localhost connection.
			// Permit only this exact additional connection on export.
			if name == "ibc" {
				const localhostJSON = `{"id":"connection-localhost","client_id":"09-localhost","versions":[{"identifier":"1","features":["ORDER_ORDERED","ORDER_UNORDERED"]}],"state":"STATE_OPEN","counterparty":{"client_id":"09-localhost","connection_id":"connection-localhost","prefix":{"key_prefix":"aWJj"}},"delay_period":"0"}`

				var localhost interface{}
				if err := json.Unmarshal([]byte(localhostJSON), &localhost); err != nil {
					return err
				}

				ref, ok := reference.(map[string]interface{})
				if !ok {
					return fmt.Errorf("AURUM_IBC_GENESIS_LOCK: invalid reference")
				}

				connections, ok := ref["connection_genesis"].(map[string]interface{})
				if !ok {
					return fmt.Errorf("AURUM_IBC_GENESIS_LOCK: invalid connection reference")
				}

				connections["connections"] = []interface{}{localhost}

				if reflect.DeepEqual(actual, reference) {
					continue
				}
			}
			return fmt.Errorf("AURUM_IBC_GENESIS_LOCK: module %s must use disabled empty Public Alpha genesis", name)
		}
	}

	return nil
}

func validateAurumIBCGenesisBytes(raw []byte) error {
	var state map[string]json.RawMessage
	if err := json.Unmarshal(raw, &state); err != nil {
		return err
	}
	return validateAurumIBCGenesis(state)
}

func ValidateAurumPublicAlphaGenesis(cdc codec.JSONCodec, state map[string]json.RawMessage) error {
	if err := ValidateAurumGenesisSupply(cdc, state); err != nil {
		return err
	}
	return validateAurumIBCGenesis(state)
}
