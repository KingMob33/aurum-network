package engine

import "testing"

// Public BIP39 test vector. Never use this mnemonic for funds.
const testMnemonic = "abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about"

func TestWalletDerivation(t *testing.T) {
	a, e := WalletAddress(testMnemonic)
	if e != nil || a != "aur19rl4cm2hmr8afy4kldpxz3fka4jguq0a69v8uw" {
		t.Fatalf("invalid address: %s %v", a, e)
	}
	b, e := WalletAddress(testMnemonic)
	if e != nil || a != b {
		t.Fatal("nondeterministic recovery")
	}
	if _, e := WalletAddress("invalid"); e == nil {
		t.Fatal("invalid mnemonic accepted")
	}
	m, e := NewMnemonic()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = WalletAddress(m); e != nil {
		t.Fatal(e)
	}
}
