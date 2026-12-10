#!/bin/bash
set -euo pipefail
umask 022

PACK=$(cd "$(dirname "$0")" && pwd)
SRC=$(cd "$PACK/../../.." && pwd)

BIN=$(realpath "${1:?Binary directory required}")
NOTICES=$(realpath "${2:?License directory required}")
OUT=$(realpath -m "${3:?Output DEB path required}")

DAEMON="$BIN/aurumd-testnet2-linux-arm64-r02"
WALLET="$BIN/aurum-wallet-testnet2-linux-arm64-r03"

test "$(uname -m)" = "aarch64"
test -x "$DAEMON"
test -x "$WALLET"
test -d "$NOTICES/daemon"
test -d "$NOTICES/wallet"
test ! -e "$OUT"
test ! -L "$OUT"

SHA=$(sha256sum "$DAEMON" | awk '{print $1}')

grep -aFq "$SHA" "$WALLET"

ROOT=$(mktemp -d)
trap 'rm -rf -- "$ROOT"' EXIT

LIB="$ROOT/usr/lib/aurum-testnet2-rpi"
DOC="$ROOT/usr/share/doc/aurum-wallet-testnet2-rpi"

install -d -m 755 \
"$ROOT/DEBIAN" \
"$ROOT/usr/bin" \
"$ROOT/usr/share/applications" \
"$LIB" "$DOC"

install -m 755 "$DAEMON" "$LIB/aurumd-testnet2-linux-arm64"
install -m 755 "$WALLET" "$LIB/aurum-wallet"

install -m 644 \
"$SRC/network/testnet-2/genesis.json" \
"$LIB/genesis.json"

echo "cfc0e1d7630db99a12ea6b6504e541aa0eaf6b51a1213d15685e42e77ca2af45  $LIB/genesis.json" |
sha256sum -c -

sed "s/6ca579d87be85805e5a4f77083ecee143140649c723d24d9fc6cd5b0ca6003d2/$SHA/g" \
"$PACK/aurum-setup-node" > "$LIB/aurum-setup-node"

chmod 755 "$LIB/aurum-setup-node"

install -m 644 \
"$PACK/aurum-linux-testnet2.service" "$LIB/"

install -m 644 "$PACK/control" "$ROOT/DEBIAN/"

install -m 644 \
"$PACK/aurum-testnet2-rpi.desktop" \
"$ROOT/usr/share/applications/"

ln -s ../lib/aurum-testnet2-rpi/aurum-wallet \
"$ROOT/usr/bin/aurum-wallet-testnet2-rpi"

ln -s ../lib/aurum-testnet2-rpi/aurum-setup-node \
"$ROOT/usr/bin/aurum-setup-node"

for F in LICENSE NOTICE THIRD-PARTY.md VENDOR-MODIFICATIONS.md
do
    if [ -f "$SRC/$F" ]; then
        install -m 644 "$SRC/$F" "$DOC/"
    fi
done

for F in README-RASPBERRY.md RELEASE-NOTES.md BUILD-RASPBERRY.md
do
    install -m 644 "$PACK/$F" "$DOC/"
done

cp -a "$NOTICES" "$DOC/licenses"

find "$ROOT" -type d -exec chmod 755 {} +
find "$DOC" -type f -exec chmod 644 {} +

dpkg-deb --root-owner-group \
-Zxz -z3 --build "$ROOT" "$OUT"

sha256sum "$OUT"

echo "ARM64 PACKAGE BUILD COMPLETE"
