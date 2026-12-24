# AURUM Windows v0.6.8 - SYNC-011

Status: TESTNET-2 release candidate.

## Engine
- CometBFT 0.38.27
- Cosmos SDK 0.53.9
- Go 1.27.5 Windows amd64
- Blockchain tree: 7313ad15fa354b1d7c5e56c85faa6918eb060c82
- Daemon SHA256: 46803381E1C9151E63BB0364E9F992C467C2C36E5028A17C030D0C745F965211
- Tested wallet SHA256: F69916732A6ED8DC71880B1BF44CB1C6B2D0D06A65BB3BC8A41E020F06235CB4

## Observed validation
- Module integrity PASS
- Regression tests 13/13 PASS
- Go vet PASS
- Windows build PASS
- Historical block and app hashes 6/6 PASS
- Full synchronization from genesis PASS
- Secure Multi-Peer 3 connected peers
- Cold database migration at H253493 PASS
- Migrated checkpoint continuity PASS
- Wallet balance read-only verification PASS

## Limits
Migration-specific candidate. Fresh-node onboarding,
independent reproduction, restart and extended security QA
remain pending. No production release authorization.

No wallet keys, node databases or private backups included.
