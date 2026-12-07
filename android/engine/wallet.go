package engine

import (
	"crypto/hmac"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	bip39 "github.com/cosmos/go-bip39"
	secp "github.com/decred/dcrd/dcrec/secp256k1/v4"
	"math/big"
	"strings"
)

func NewMnemonic() (string, error) {
	e, err := bip39.NewEntropy(256)
	if err != nil {
		return "", err
	}
	defer clear(e)
	return bip39.NewMnemonic(e)
}
func WalletAddress(mnemonic string) (string, error) {
	k, err := walletKey(mnemonic)
	if err != nil {
		return "", err
	}
	defer k.Zero()
	return walletAddress(k.PubKey().SerializeCompressed()), nil
}
func mac512(key, data []byte) []byte {
	h := hmac.New(sha512.New, key)
	h.Write(data)
	return h.Sum(nil)
}

// Standard Cosmos BIP44 path m/44'/118'/0'/0/0, no optional passphrase.
// Must be verified against the deployed AURUM CLI before external use.
func walletKey(mnemonic string) (*secp.PrivateKey, error) {
	mnemonic = strings.Join(strings.Fields(mnemonic), " ")
	if !bip39.IsMnemonicValid(mnemonic) {
		return nil, errors.New("Invalid BIP39 mnemonic")
	}
	seed := bip39.NewSeed(mnemonic, "")
	defer clear(seed)
	master := mac512([]byte("Bitcoin seed"), seed)
	defer clear(master)
	key := append([]byte(nil), master[:32]...)
	defer clear(key)
	cc := append([]byte(nil), master[32:]...)
	defer clear(cc)
	order := secp.S256().Params().N
	valid := func(b []byte) bool { v := new(big.Int).SetBytes(b); return v.Sign() > 0 && v.Cmp(order) < 0 }
	if !valid(key) {
		return nil, errors.New("Invalid master key")
	}
	for _, i := range []uint32{44 | 0x80000000, 118 | 0x80000000, 0x80000000, 0, 0} {
		var data []byte
		if i >= 0x80000000 {
			data = append([]byte{0}, key...)
		} else {
			p := secp.PrivKeyFromBytes(key)
			data = p.PubKey().SerializeCompressed()
			p.Zero()
		}
		var idx [4]byte
		binary.BigEndian.PutUint32(idx[:], i)
		data = append(data, idx[:]...)
		next := mac512(cc, data)
		clear(data)
		left := new(big.Int).SetBytes(next[:32])
		if left.Cmp(order) >= 0 {
			clear(next)
			return nil, errors.New("Invalid child key")
		}
		left.Add(left, new(big.Int).SetBytes(key))
		left.Mod(left, order)
		if left.Sign() == 0 {
			clear(next)
			return nil, errors.New("Invalid child key")
		}
		left.FillBytes(key)
		copy(cc, next[32:])
		clear(next)
	}
	return secp.PrivKeyFromBytes(key), nil
}
