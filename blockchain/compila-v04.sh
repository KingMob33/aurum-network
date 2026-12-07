#!/usr/bin/env bash
set -e
set -o pipefail
umask 077

export PATH="$HOME/aurum-tools/go/bin:$PATH"
export GOMAXPROCS=2
export GOTOOLCHAIN=local
export GOWORK=off

LAB="$HOME/aurum-lab"

cd "$LAB/aurum-v04"

echo "===== BUILD AURUM V0.4 ====="

nice -n 10 go build \
    -p=2 \
    -mod=readonly \
    -trimpath \
    -o "$LAB/bin/aurumd-v04" \
    ./cmd/aurumd

echo "===== BUILD COMPLETE ====="

ls -lh "$LAB/bin/aurumd-v04"
sha256sum "$LAB/bin/aurumd-v04"

echo "===== RESOURCES ====="

free -h
df -h .
