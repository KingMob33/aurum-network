# AURUM Raspberry Pi ARM64 build

Validated platform: Raspberry Pi 5, Debian 12.

Required tools:
- Go with automatic toolchain selection.
- GCC, Git, pkg-config and Python 3.11 or newer.
- OpenGL, X11, Wayland and xkbcommon development headers.
- dpkg-deb for Debian packaging.

From the repository root:

    bash linux/packaging/rpi/build-arm64.sh /tmp/aurum-arm64-build

Blockchain toolchain: Go 1.26.11.
Wallet toolchain: Go 1.27.4.

Preserve go.mod, go.sum and local module replacements.

The build script computes the daemon SHA-256 and embeds
it in the wallet. Never disable integrity verification.

The node setup tool also pins the daemon SHA-256.
For modified builds, update that pin to match the
new daemon before preparing the installer.

For rebuilding against modified LGPL/MPL libraries,
extract the corresponding dependency source archive
and configure a local module replacement in a separate
working copy. Preserve all applicable licenses.

The dependency source archive and its manifest
accompany the binary release.

Byte-for-byte reproducibility is not claimed.

Testnet only. No real funds.
