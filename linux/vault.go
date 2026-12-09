package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	engine "aurum.local/chat-p2p"
	"golang.org/x/crypto/argon2"
)

const (
	vaultVersion = 1
	vaultMaxSize = 16384
	vaultContext = "AURUM:aurum-testnet-2:vault:v1"
)

type walletVault struct {
	Version    int    `json:"version"`
	Address    string `json:"address"`
	Alias      string `json:"alias"`
	Salt       []byte `json:"salt"`
	Nonce      []byte `json:"nonce"`
	Ciphertext []byte `json:"ciphertext"`
}

func walletVaultDir() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(
		root, "aurum", "testnet-2", "wallets",
	), nil
}

func ensureVaultDir(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}

	info, err := os.Lstat(dir)

	if err != nil {
		return err
	}

	if !info.IsDir() || info.Mode().Perm() != 0700 {
		return errors.New(
			"Wallet directory must be private (0700)",
		)
	}

	return nil
}

func validAlias(alias string) bool {
	n := utf8.RuneCountInString(alias)

	if n < 1 || n > 40 {
		return false
	}

	for _, r := range alias {
		if unicode.IsControl(r) {
			return false
		}
	}

	return utf8.ValidString(alias)
}

func validatePassword(password []byte) error {
	if len(password) < 12 || len(password) > 1024 {
		return errors.New(
			"Use a strong password of at least 12 bytes",
		)
	}
	return nil
}

func vaultAAD(v walletVault) []byte {
	return []byte(
		vaultContext + "\x00" +
			v.Address + "\x00" + v.Alias,
	)
}

func vaultCipher(
	password, salt []byte,
) (cipher.AEAD, error) {

	key := argon2.IDKey(
		password,
		salt,
		3,
		64*1024,
		4,
		32,
	)

	defer clear(key)

	block, err := aes.NewCipher(key)

	if err != nil {
		return nil, err
	}

	return cipher.NewGCM(block)
}

func saveWallet(
	dir, alias, mnemonic string,
	password []byte,
) (string, error) {

	alias = strings.TrimSpace(alias)
	mnemonic = strings.Join(
		strings.Fields(mnemonic), " ",
	)

	if !validAlias(alias) {
		return "", errors.New("Invalid wallet alias")
	}

	if err := validatePassword(password); err != nil {
		return "", err
	}

	if len(mnemonic) > 512 {
		return "", errors.New("Invalid recovery phrase")
	}

	address, err := engine.WalletAddress(mnemonic)

	if err != nil {
		return "", errors.New("Invalid recovery phrase")
	}

	if !addressPattern.MatchString(address) {
		return "", errors.New("Invalid derived address")
	}

	if err := ensureVaultDir(dir); err != nil {
		return "", err
	}

	path := filepath.Join(dir, address+".json")

	if _, err := os.Lstat(path); err == nil {
		return "", errors.New("Wallet already exists")
	} else if !os.IsNotExist(err) {
		return "", err
	}

	v := walletVault{
		Version: vaultVersion,
		Address: address,
		Alias:   alias,
		Salt:    make([]byte, 16),
	}

	if _, err := rand.Read(v.Salt); err != nil {
		return "", err
	}

	aead, err := vaultCipher(password, v.Salt)

	if err != nil {
		return "", err
	}

	v.Nonce = make([]byte, aead.NonceSize())

	if _, err := rand.Read(v.Nonce); err != nil {
		return "", err
	}

	plaintext := []byte(mnemonic)
	defer clear(plaintext)

	v.Ciphertext = aead.Seal(
		nil, v.Nonce, plaintext, vaultAAD(v),
	)

	data, err := json.MarshalIndent(v, "", "  ")

	if err != nil {
		return "", err
	}

	f, err := os.CreateTemp(dir, ".wallet-*")

	if err != nil {
		return "", err
	}

	defer os.Remove(f.Name())
	defer f.Close()

	if _, err := f.Write(data); err != nil {
		return "", err
	}

	if err := f.Sync(); err != nil {
		return "", err
	}

	if err := f.Close(); err != nil {
		return "", err
	}

	// Publish atomically without replacing a wallet.
	if err := os.Link(f.Name(), path); err != nil {
		return "", err
	}

	d, err := os.Open(dir)

	if err != nil {
		return "", err
	}

	defer d.Close()

	if err := d.Sync(); err != nil {
		return "", err
	}

	return address, nil
}

func readVault(
	dir, address string,
) (walletVault, error) {

	var v walletVault

	if !addressPattern.MatchString(address) {
		return v, errors.New("Invalid address")
	}

	if err := ensureVaultDir(dir); err != nil {
		return v, err
	}

	path := filepath.Join(dir, address+".json")

	info, err := os.Lstat(path)

	if err != nil {
		return v, err
	}

	if !info.Mode().IsRegular() ||
		info.Mode().Perm() != 0600 ||
		info.Size() > vaultMaxSize {

		return v, errors.New(
			"Unsafe wallet file",
		)
	}

	f, err := os.Open(path)

	if err != nil {
		return v, err
	}

	defer f.Close()

	data, err := io.ReadAll(
		io.LimitReader(f, vaultMaxSize+1),
	)

	if err != nil {
		return v, err
	}

	if len(data) > vaultMaxSize {
		return v, errors.New("Wallet file too large")
	}

	if err := json.Unmarshal(data, &v); err != nil {
		return v, errors.New("Invalid wallet file")
	}

	if v.Version != vaultVersion ||
		v.Address != address ||
		!validAlias(v.Alias) ||
		len(v.Salt) != 16 ||
		len(v.Nonce) != 12 ||
		len(v.Ciphertext) < 17 ||
		len(v.Ciphertext) > 528 {

		return v, errors.New("Invalid vault format")
	}

	return v, nil
}

func unlockWallet(
	dir, address string,
	password []byte,
) ([]byte, error) {

	if err := validatePassword(password); err != nil {
		return nil, err
	}

	v, err := readVault(dir, address)

	if err != nil {
		return nil, err
	}

	aead, err := vaultCipher(password, v.Salt)

	if err != nil {
		return nil, err
	}

	plaintext, err := aead.Open(
		nil, v.Nonce, v.Ciphertext, vaultAAD(v),
	)

	if err != nil {
		return nil, errors.New(
			"Wrong password or damaged wallet",
		)
	}

	derived, err := engine.WalletAddress(
		string(plaintext),
	)

	if err != nil || derived != address {
		clear(plaintext)
		return nil, errors.New(
			"Wallet identity verification failed",
		)
	}

	return plaintext, nil
}
