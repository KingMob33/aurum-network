#!/bin/bash
set -euo pipefail

SRC=$(cd "$(dirname "$0")/../../.." && pwd)

test "$(uname -m)" = "aarch64"

OUT=$(realpath -m "${1:?Specify output directory}")
mkdir -p "$OUT"

DAEMON="$OUT/aurumd-testnet2-linux-arm64-r02"
WALLET="$OUT/aurum-wallet-testnet2-linux-arm64-r03"

test ! -e "$DAEMON"
test ! -e "$WALLET"

export GOENV=off
export GOWORK=off
export GOOS=linux
export GOARCH=arm64
export GOMAXPROCS=3
export GOPROXY=https://proxy.golang.org
export GOSUMDB=sum.golang.org

(
    cd "$SRC/blockchain"
    export GOTOOLCHAIN=go1.26.11
    export CGO_ENABLED=0

    go build -p 3 \
    -mod=readonly \
    -trimpath \
    -buildvcs=false \
    -o "$DAEMON" ./cmd/aurumd
)

SHA=$(sha256sum "$DAEMON" | awk '{print $1}')

RELAY="/ip4/144.24.241.73/tcp/18105/p2p/12D3KooWSq2PP5u4X9nhkkFbptsfTmR2pp1Z3qDSYduUjNW2djZn"

DIRECTORY="https://144.24.241.73:18108"

(
    cd "$SRC/linux"
    export GOTOOLCHAIN=go1.27.4
    export CGO_ENABLED=1

    go build -p 3 \
    -mod=readonly \
    -trimpath \
    -buildvcs=false \
    -ldflags="-X main.localARM64BinarySHA=$SHA -X aurum.local/chat-p2p.relayAddress=$RELAY -X aurum.local/chat-p2p.directoryOrigin=$DIRECTORY" \
    -o "$WALLET" .
)

sha256sum "$DAEMON" "$WALLET"

echo "ARM64 BUILD COMPLETE"
