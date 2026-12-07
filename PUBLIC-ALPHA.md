# Public Alpha v0.1.0

## Scope

Windows desktop wallet, blockchain, full node, identity, chat, relay, directory and explorer source code.

## Internal validation

- Distributed Testnet consensus and transaction fee burning verified.
- Windows wallet creation and recovery tested.
- Windows full node synchronization over WAN tested.
- Bidirectional Windows and Android diagnostic messaging tested.
- Six Go components rebuilt successfully.
- Directory regression tests: 11 passed.
- Final Windows package: 13 files and six compiled integrity pins verified.
- Final Windows graphical startup and relay connection verified.
- Automated secret and dependency vulnerability scans completed.

## Limitations

This is an internal engineering audit, not an independent security certification.
The final startup check does not constitute a new full end-to-end test of every rebuilt component.
The network is operated by a single operator with limited gateway and relay redundancy.
Chat licensing is not enforced in the current Testnet implementation.
One dependency advisory remains, with no affected symbols identified by the binary scanner.
Explorer configuration was syntax checked; its modified runtime configuration requires further validation.
Independent reproducibility, extended stability testing and production economic validation remain outstanding.
Android APK distribution, offline radio, advanced anonymity and AI are outside this release.
Messaging is off-chain. Transport encryption does not eliminate metadata exposure.
No mainnet or real funds.
