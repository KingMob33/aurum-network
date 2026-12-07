# Windows installation

## Requirements

- Windows x64.
- .NET Framework 4.8.
- Microsoft Edge WebView2 Runtime.
- Internet connection.
- Sufficient disk space for blockchain data.

## Installation

1. Download the Windows release archive.
2. Verify its SHA256 checksum.
3. Extract the entire archive into a dedicated folder.
4. Keep all application files together.
5. Launch AurumDesktop-v067.exe.
6. Create a new testnet wallet.
7. Allow the local full node to synchronize.
8. Use testnet AUR only.

The WebView2 Runtime is a separate prerequisite
if it is not already installed.

The supplied directory-ca.crt is an application
trust file. Do not install it as a system-wide
trusted root certificate.

## Chat

Open the Security section to activate a chat identity.
Then open P2P Chat and add a testnet contact.

Offline messages may remain queued until the
recipient becomes available.

## Important

Do not share wallet passwords or recovery phrases.

Testnet 2 is separate from previous AURUM networks.
Do not import valuable production wallet credentials.

Keep backups of your test wallet and chat identity.

Do not disable integrity checks, antivirus protection
or Windows security features to run this software.

## Source code

The corresponding source bundle is distributed
alongside the Windows release.

See BUILD.md for rebuilding instructions and
THIRD-PARTY.md for dependency licensing information.
