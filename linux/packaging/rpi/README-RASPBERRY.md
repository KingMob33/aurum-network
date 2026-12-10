# AURUM Raspberry Pi Edition

Version: v0.1.0-rpi-alpha1
Network: aurum-testnet-2
Architecture: Linux ARM64
Validated platform: Raspberry Pi 5, Debian 12

## Installation

    sudo apt install ./aurum-wallet-linux-arm64.deb

For a fresh full node, run as an ordinary user:

    aurum-setup-node

Open AURUM Wallet from the applications menu, select
Full Node mode and start the local node from Nodes.

Wait for synchronization before using the wallet.

Existing node installations are not overwritten.
The setup tool does not automatically start the node.

## Security

- Local transaction signing.
- Encrypted wallet storage.
- Daemon and genesis integrity verification.
- Local-only blockchain RPC and REST.
- Fresh node identity for each installation.

This software is experimental.
Testnet only. Do not use real funds.

## Source code

https://github.com/KingMob33/aurum-network
