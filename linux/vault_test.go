package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	engine "aurum.local/chat-p2p"
)

func TestEncryptedWalletVault(t *testing.T) {

	dir := filepath.Join(t.TempDir(), "wallets")

	mnemonic, err := engine.NewMnemonic()

	if err != nil {
		t.Fatal("Mnemonic generation failed")
	}

	password := []byte("LIN004 synthetic test password")
	defer clear(password)

	address, err := saveWallet(
		dir, "Test Wallet", mnemonic, password,
	)

	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(dir, address+".json")

	original, err := os.ReadFile(path)

	if err != nil {
		t.Fatal(err)
	}

	t.Run("NoPlaintextMnemonic", func(t *testing.T) {
		if bytes.Contains(original, []byte(mnemonic)) {
			t.Fatal("Plaintext recovery phrase detected")
		}
	})

	t.Run("PrivatePermissions", func(t *testing.T) {
		info, err := os.Stat(path)

		if err != nil {
			t.Fatal(err)
		}

		if info.Mode().Perm() != 0600 {
			t.Fatal("Unsafe permissions")
		}
	})

	t.Run("UnlockAndIdentity", func(t *testing.T) {
		recovered, err := unlockWallet(
			dir, address, password,
		)

		if err != nil {
			t.Fatal(err)
		}

		defer clear(recovered)

		if !bytes.Equal(recovered, []byte(mnemonic)) {
			t.Fatal("Recovery mismatch")
		}
	})

	t.Run("WrongPasswordRejected", func(t *testing.T) {
		recovered, err := unlockWallet(
			dir, address,
			[]byte("incorrect synthetic password"),
		)

		clear(recovered)

		if err == nil {
			t.Fatal("Wrong password accepted")
		}
	})

	t.Run("DuplicateRejected", func(t *testing.T) {
		_, err := saveWallet(
			dir, "Duplicate", mnemonic, password,
		)

		if err == nil {
			t.Fatal("Duplicate wallet accepted")
		}

		after, err := os.ReadFile(path)

		if err != nil || !bytes.Equal(original, after) {
			t.Fatal("Existing wallet was modified")
		}
	})

	t.Run("InvalidMnemonicRejected", func(t *testing.T) {
		_, err := saveWallet(
			dir, "Invalid",
			"not a valid recovery phrase",
			password,
		)

		if err == nil {
			t.Fatal("Invalid mnemonic accepted")
		}
	})

	t.Run("WeakPasswordRejected", func(t *testing.T) {
		_, err := saveWallet(
			dir, "Weak", mnemonic, []byte("123"),
		)

		if err == nil {
			t.Fatal("Short password accepted")
		}
	})

	t.Run("CiphertextTamperRejected", func(t *testing.T) {

		defer func() {
			if err := os.WriteFile(
				path, original, 0600,
			); err != nil {
				t.Fatal(err)
			}
		}()

		var v walletVault

		if err := json.Unmarshal(original, &v); err != nil {
			t.Fatal(err)
		}

		v.Ciphertext[0] ^= 1

		modified, err := json.Marshal(v)

		if err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(
			path, modified, 0600,
		); err != nil {
			t.Fatal(err)
		}

		recovered, err := unlockWallet(
			dir, address, password,
		)

		clear(recovered)

		if err == nil {
			t.Fatal("Modified ciphertext accepted")
		}
	})

	t.Run("AliasTamperRejected", func(t *testing.T) {

		defer func() {
			if err := os.WriteFile(
				path, original, 0600,
			); err != nil {
				t.Fatal(err)
			}
		}()

		var v walletVault

		if err := json.Unmarshal(original, &v); err != nil {
			t.Fatal(err)
		}

		v.Alias = "Modified alias"

		modified, err := json.Marshal(v)

		if err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(
			path, modified, 0600,
		); err != nil {
			t.Fatal(err)
		}

		recovered, err := unlockWallet(
			dir, address, password,
		)

		clear(recovered)

		if err == nil {
			t.Fatal("Modified metadata accepted")
		}
	})

	t.Run("MultipleWallets", func(t *testing.T) {

		second, err := engine.NewMnemonic()

		if err != nil {
			t.Fatal(err)
		}

		secondAddress, err := saveWallet(
			dir, "Second Wallet", second, password,
		)

		if err != nil {
			t.Fatal(err)
		}

		if secondAddress == address {
			t.Fatal("Wallet address collision")
		}

		recovered, err := unlockWallet(
			dir, secondAddress, password,
		)

		if err != nil {
			t.Fatal(err)
		}

		defer clear(recovered)

		if !bytes.Equal(recovered, []byte(second)) {
			t.Fatal("Second wallet recovery failed")
		}
	})
}
