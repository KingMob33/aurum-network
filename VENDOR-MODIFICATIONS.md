# Vendor modifications

AURUM Public Alpha v0.1.0

Original upstream copyright, authorship and license
terms remain applicable. AURUM does not claim
authorship of the upstream components.

The following inventory records changes relative
to the locally cached declared upstream versions.
The vendored directories contain selected source
trees rather than complete upstream repositories.

## Modification inventory

| File | Change |
|---|---|
| `blockchain/third_party/cosmos-sdk/go.mod` | MODIFIED |
| `blockchain/third_party/cosmos-sdk/crypto/armor.go` | MODIFIED |
| `blockchain/third_party/cosmos-sdk/crypto/aurum_armor_checksum.go` | ADDED |
| `blockchain/third_party/cosmos-sdk/crypto/aurum_armor_checksum_test.go` | ADDED |
| `blockchain/third_party/cosmos-sdk/x/bank/keeper/keeper.go` | MODIFIED |
| `blockchain/third_party/cosmos-sdk/x/genutil/client/cli/gentx.go` | MODIFIED |
| `blockchain/third_party/cosmos-sdk/x/genutil/client/cli/validate_genesis.go` | MODIFIED |
| `blockchain/third_party/cosmos-sdk/x/staking/client/cli/tx.go` | MODIFIED |
| `blockchain/third_party/cosmos-sdk/x/staking/keeper/aurum_collateral.go` | ADDED |
| `blockchain/third_party/cosmos-sdk/x/staking/keeper/genesis.go` | MODIFIED |
| `blockchain/third_party/cosmos-sdk/x/staking/keeper/params.go` | MODIFIED |
| `blockchain/third_party/cosmos-sdk/x/staking/keeper/val_state_change.go` | MODIFIED |
| `blockchain/third_party/cosmos-sdk/x/staking/types/msg.go` | MODIFIED |
| `blockchain/third_party/cosmos-sdk/x/staking/types/params.go` | MODIFIED |
| `identity/third_party/cosmos-sdk/go.mod` | MODIFIED |
| `identity/third_party/cosmos-sdk/crypto/armor.go` | MODIFIED |
| `identity/third_party/cosmos-sdk/crypto/aurum_armor_checksum.go` | ADDED |
| `identity/third_party/cosmos-sdk/crypto/aurum_armor_checksum_test.go` | ADDED |
| `identity/third_party/cosmos-sdk/x/bank/keeper/keeper.go` | MODIFIED |
| `blockchain/third_party/ibc-go/modules/apps/27-interchain-accounts/controller/keeper/aurum_ibc_lock_test.go` | ADDED |
| `blockchain/third_party/ibc-go/modules/apps/27-interchain-accounts/controller/keeper/msg_server.go` | MODIFIED |
| `blockchain/third_party/ibc-go/modules/apps/27-interchain-accounts/controller/types/params.go` | MODIFIED |
| `blockchain/third_party/ibc-go/modules/apps/27-interchain-accounts/host/keeper/aurum_ibc_lock_test.go` | ADDED |
| `blockchain/third_party/ibc-go/modules/apps/27-interchain-accounts/host/keeper/msg_server.go` | MODIFIED |
| `blockchain/third_party/ibc-go/modules/apps/27-interchain-accounts/host/types/params.go` | MODIFIED |
| `blockchain/third_party/ibc-go/modules/apps/transfer/keeper/aurum_ibc_lock_test.go` | ADDED |
| `blockchain/third_party/ibc-go/modules/apps/transfer/keeper/msg_server.go` | MODIFIED |
| `blockchain/third_party/ibc-go/modules/apps/transfer/types/params.go` | MODIFIED |
| `blockchain/third_party/ibc-go/modules/core/02-client/types/params.go` | MODIFIED |
| `blockchain/third_party/ibc-go/modules/core/keeper/aurum_connection_lock_test.go` | ADDED |
| `blockchain/third_party/ibc-go/modules/core/keeper/aurum_ibc_lock_test.go` | ADDED |
| `blockchain/third_party/ibc-go/modules/core/keeper/msg_server.go` | MODIFIED |
| `mobile/engine/third_party/anet/interface_android.go` | MODIFIED |

## Purpose of modifications

- Blockchain Cosmos SDK: native supply controls, mint restrictions, validator collateral enforcement, staking denomination and genesis validation.
- Identity Cosmos SDK: local bank keeper modification.
- IBC-Go: disable unsupported IBC functionality during the Public Alpha and test enforcement.
- anet: Android compatibility adjustment.

## Build and distribution

Modification notices do not alter runtime logic.
Independent builds may produce different binary hashes.
Desktop executable integrity pins must match the
actual trusted binaries used for packaging.
Do not disable integrity checks to accommodate
a locally rebuilt executable.

Generated mobile AAR and source JAR artifacts are
excluded from this source distribution.

This inventory is not a completed legal audit.
See THIRD-PARTY.md for remaining licensing work.

## SEC009 final reconciliation

Compared with locally cached Cosmos SDK v0.53.6, IBC-Go v10.4.0 and anet v0.0.5. The comparison identified 5112 matching files, 23 modified files and 10 added files before notice normalization. Changes include armor checksum compatibility and dependency manifest updates. This is not independent upstream authentication or legal certification.
