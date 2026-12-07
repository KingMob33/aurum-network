package engine

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"google.golang.org/protobuf/encoding/protowire"
)

const transferChain = "aurum-testnet-2"
const transferFee = "10000"
const transferGas uint64 = 200000

// Check exact account HRP, length and BIP173 checksum (20-byte account).
func validTransferAddress(a string) bool {
	if len(a) != 42 || !strings.HasPrefix(a, "aur1") {
		return false
	}
	const alphabet = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"
	gen := [...]uint32{0x3b6a57b2, 0x26508e6d, 0x1ea119fa, 0x3d4233dd, 0x2a1462b3}
	chk := uint32(1)
	step := func(v byte) {
		top := chk >> 25
		chk = ((chk & 0x1ffffff) << 5) ^ uint32(v)
		for i, g := range gen {
			if (top>>i)&1 == 1 {
				chk ^= g
			}
		}
	}
	for _, c := range []byte("aur") {
		step(c >> 5)
	}
	step(0)
	for _, c := range []byte("aur") {
		step(c & 31)
	}
	for _, c := range []byte(a[4:]) {
		v := strings.IndexByte(alphabet, c)
		if v < 0 {
			return false
		}
		step(byte(v))
	}
	return chk == 1
}

func txBytes(b []byte, n protowire.Number, value []byte) []byte {
	return protowire.AppendBytes(protowire.AppendTag(b, n, protowire.BytesType), value)
}
func txString(b []byte, n protowire.Number, value string) []byte { return txBytes(b, n, []byte(value)) }
func txUint(b []byte, n protowire.Number, value uint64) []byte {
	if value == 0 {
		return b
	}
	return protowire.AppendVarint(protowire.AppendTag(b, n, protowire.VarintType), value)
}
func txAny(kind string, value []byte) []byte { return txBytes(txString(nil, 1, kind), 2, value) }
func txCoin(amount string) []byte            { return txString(txString(nil, 1, "uaur"), 2, amount) }

// These fields are deliberately restricted to the chain's ordinary MsgSend.
func transferParts(from, to, amount string, pub []byte, seq, timeout uint64) ([]byte, []byte) {
	msg := txBytes(txString(txString(nil, 1, from), 2, to), 3, txCoin(amount))
	body := txUint(txBytes(nil, 1, txAny("/cosmos.bank.v1beta1.MsgSend", msg)), 3, timeout)
	pubAny := txAny("/cosmos.crypto.secp256k1.PubKey", txBytes(nil, 1, pub))
	mode := txBytes(nil, 1, txUint(nil, 1, 1)) // ModeInfo.Single, SIGN_MODE_DIRECT
	signer := txUint(txBytes(txBytes(nil, 1, pubAny), 2, mode), 3, seq)
	fee := txUint(txBytes(nil, 1, txCoin(transferFee)), 2, transferGas)
	auth := txBytes(txBytes(nil, 1, signer), 2, fee)
	return body, auth
}
func transferSignDoc(body, auth []byte, account uint64) []byte {
	return txUint(txString(txBytes(txBytes(nil, 1, body), 2, auth), 3, transferChain), 4, account)
}
func transferRaw(body, auth, sig []byte) []byte {
	return txBytes(txBytes(txBytes(nil, 1, body), 2, auth), 3, sig)
}
func canonicalUint(s string) (uint64, error) {
	v, e := strconv.ParseUint(s, 10, 64)
	if e != nil || strconv.FormatUint(v, 10) != s {
		return 0, errors.New("Invalid unsigned decimal integer")
	}
	return v, nil
}

// SignTransfer creates TxRaw locally; it never accesses the network or broadcasts.
// Amount is a positive integer in uaur, not AUR. Height must be a fresh trusted
// snapshot obtained by the native caller; caller is responsible for confirmation.
func SignTransfer(mnemonic, from, to, amount, account, sequence, height string) (string, error) {
	if !validTransferAddress(from) || !validTransferAddress(to) || from == to {
		return "", errors.New("Invalid transfer addresses")
	}
	a, e := canonicalUint(amount)
	if e != nil || a == 0 || a > 100000000000000 {
		return "", errors.New("Invalid transfer amount")
	}
	n, e := canonicalUint(account)
	if e != nil {
		return "", e
	}
	q, e := canonicalUint(sequence)
	if e != nil {
		return "", e
	}
	h, e := canonicalUint(height)
	if e != nil || h == 0 || h > ^uint64(0)-30 {
		return "", errors.New("Invalid block height")
	}
	k, e := walletKey(mnemonic)
	if e != nil {
		return "", e
	}
	defer k.Zero()
	pub := k.PubKey().SerializeCompressed()
	if walletAddress(pub) != from {
		return "", errors.New("Wallet address mismatch")
	}
	timeout := h + 30
	body, auth := transferParts(from, to, amount, pub, q, timeout)
	digest := sha256.Sum256(transferSignDoc(body, auth, n))
	compact := ecdsa.SignCompact(k, digest[:], true)
	if len(compact) != 65 {
		return "", errors.New("Invalid signature length")
	}
	raw := transferRaw(body, auth, compact[1:]) // Cosmos expects fixed r||s, not recovery header.
	txid := sha256.Sum256(raw)
	out := struct {
		TxBytes string `json:"tx_bytes"`
		TxID    string `json:"txhash"`
		Timeout string `json:"timeout_height"`
	}{base64.StdEncoding.EncodeToString(raw), strings.ToUpper(hex.EncodeToString(txid[:])), strconv.FormatUint(timeout, 10)}
	b, e := json.Marshal(out)
	return string(b), e
}
