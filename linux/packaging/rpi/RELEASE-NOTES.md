# AURUM v0.1.0-rpi-alpha1

First native Raspberry Pi ARM64 release candidate.

## Components

- Wallet ARM64 R03, Go 1.27.4.
- Blockchain ARM64 R02, Go 1.26.11.
- Cosmos SDK 0.53.6.
- CometBFT 0.38.21.

## Validated features

- Full node synchronization.
- Send and receive.
- Staking delegation.
- Persistent encrypted wallet.
- Portfolio dashboard.
- Bidirectional P2P chat.
- Local node start and stop.
- Fresh node initialization.
- Existing installation protection.

## Security checks

- 25 SDK signature and negative checks passed.
- Binary and genesis SHA-256 verification.
- Local storage permission checks.
- Go vulnerability scanning.
- Fourteen reported Go standard-library findings
  resolved by rebuilding the daemon.

Internal pre-release testing only.
No independent security certification.
