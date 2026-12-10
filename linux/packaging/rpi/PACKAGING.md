# Raspberry Pi Debian packaging

Build the ARM64 executables using build-arm64.sh.

Download and verify PackagingNotices.tar.gz
from the matching GitHub release.

Extract it into a separate directory.

From the repository root:

    bash linux/packaging/rpi/package-arm64.sh \
      /path/to/arm64-build \
      /path/to/extracted/licenses \
      /tmp/aurum-wallet-linux-arm64.deb

The packaging script preserves daemon integrity checks.

For modified dependencies, regenerate the applicable
license notices and corresponding source materials.

The release provides the collected dependency source
archives and build instructions.

Package payload reconstruction was tested.
Byte-identical archive reproducibility is not claimed.

Experimental Testnet software. No real funds.
