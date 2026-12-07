# AURUM Network - Public Alpha v0.1.0

Experimental public release for aurum-testnet-2.

## Available platforms

- Windows x64: desktop wallet, local full node, staking and chat.
- Android ARM64: mobile wallet, local transaction signing,
  staking and chat.

## Tested functionality

- Wallet creation and AUR transfers.
- Delegate, redelegate, undelegate and reward claims.
- Transaction history.
- Wallet identity publication and encrypted chat.
- Android-to-Windows messaging over mobile internet.
- Android chat history persistence and automatic reconnection.

## Known limitations

- Testnet AUR has no promised monetary value.
- Testnet rewards and halvings are deliberately accelerated.
- Initial validators are operated by the same operator.
- Relay, directory and mobile API infrastructure remain centralized.
- Mobile clients trust the configured HTTPS API for chain data.
- Android chat reconnection can be delayed.
- Closed-app/background delivery is not guaranteed.
- Windows packages are not Authenticode signed.
- The external Android SDK fixture test was skipped.
- Independent external testing and security review are incomplete.
- This release has not received an independent security audit.

Use test wallets only. Never enter a recovery phrase holding real funds.

## Downloads

Use the official GitHub release assets and verify their SHA256 hashes.

The Android APK is signed with the AURUM release certificate.
Certificate SHA256:

7a86b2217b2ab764096ee528a1c2b2215b82514019f4b5a0a8b4347b21dda7d8

Windows and Android source archives and third-party licenses
accompany the release.

## Next platforms

Linux x64, Raspberry Pi ARM64 and iOS.
