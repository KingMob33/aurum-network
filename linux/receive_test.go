package main

import (
	"testing"

	engine "aurum.local/chat-p2p"
)

func TestWalletQRCode(t *testing.T) {

	mnemonic, err := engine.NewMnemonic()

	if err != nil {
		t.Fatal("Test wallet generation failed")
	}

	address, err := engine.WalletAddress(mnemonic)

	if err != nil {
		t.Fatal("Address derivation failed")
	}

	img, err := walletQRCode(address)

	if err != nil || img == nil {
		t.Fatal("QR generation failed")
	}

	if img.Bounds().Dx() != 320 ||
		img.Bounds().Dy() != 320 {
		t.Fatal("Invalid QR image size")
	}

	for _, bad := range []string{
		"",
		"invalid",
		address[:len(address)-1],
		"bitcoin:invalid",
	} {

		if _, err := walletQRCode(bad); err == nil {
			t.Fatal("Invalid address accepted")
		}
	}
}
