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
)

const stakingGas uint64 = 400000

func validValidatorAddress(a string) bool {
	const hrp = "aurvaloper"
	const alphabet = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"
	if len(a) != len(hrp)+1+38 || !strings.HasPrefix(a, hrp+"1") {
		return false
	}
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
	for _, c := range []byte(hrp) {
		step(c >> 5)
	}
	step(0)
	for _, c := range []byte(hrp) {
		step(c & 31)
	}
	for _, c := range []byte(a[len(hrp)+1:]) {
		v := strings.IndexByte(alphabet, c)
		if v < 0 {
			return false
		}
		step(byte(v))
	}
	return chk == 1
}

func stakingMessage(op, from, src, dst, amount string) (string, []byte, error) {
	if !validTransferAddress(from) || !validValidatorAddress(src) {
		return "", nil, errors.New("Invalid staking address")
	}
	if op == "claim" {
		if dst != "" || amount != "0" {
			return "", nil, errors.New("Invalid reward claim")
		}
		return "/cosmos.distribution.v1beta1.MsgWithdrawDelegatorReward", txString(txString(nil, 1, from), 2, src), nil
	}
	a, e := canonicalUint(amount)
	if e != nil || a == 0 || a > 100000000000000 {
		return "", nil, errors.New("Invalid staking amount")
	}
	msg := txString(txString(nil, 1, from), 2, src)
	if op == "redelegate" {
		if !validValidatorAddress(dst) || dst == src {
			return "", nil, errors.New("Invalid destination validator")
		}
		return "/cosmos.staking.v1beta1.MsgBeginRedelegate", txBytes(txString(msg, 3, dst), 4, txCoin(amount)), nil
	}
	if dst != "" {
		return "", nil, errors.New("Unexpected destination")
	}
	switch op {
	case "delegate":
		return "/cosmos.staking.v1beta1.MsgDelegate", txBytes(msg, 3, txCoin(amount)), nil
	case "undelegate":
		return "/cosmos.staking.v1beta1.MsgUndelegate", txBytes(msg, 3, txCoin(amount)), nil
	default:
		return "", nil, errors.New("Unknown staking operation")
	}
}
func stakingParts(kind string, msg, pub []byte, seq, timeout uint64) ([]byte, []byte) {
	body := txUint(txBytes(nil, 1, txAny(kind, msg)), 3, timeout)
	pubAny := txAny("/cosmos.crypto.secp256k1.PubKey", txBytes(nil, 1, pub))
	mode := txBytes(nil, 1, txUint(nil, 1, 1))
	signer := txUint(txBytes(txBytes(nil, 1, pubAny), 2, mode), 3, seq)
	fee := txUint(txBytes(nil, 1, txCoin(transferFee)), 2, stakingGas)
	return body, txBytes(txBytes(nil, 1, signer), 2, fee)
}

// SignStake only builds and signs a single, allowlisted operation, never broadcasts.
func SignStake(mnemonic, op, from, src, dst, amount, account, sequence, height string) (string, error) {
	kind, msg, e := stakingMessage(op, from, src, dst, amount)
	if e != nil {
		return "", e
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
	body, auth := stakingParts(kind, msg, pub, q, timeout)
	digest := sha256.Sum256(transferSignDoc(body, auth, n))
	sig := ecdsa.SignCompact(k, digest[:], true)
	if len(sig) != 65 {
		return "", errors.New("Invalid signature length")
	}
	raw := transferRaw(body, auth, sig[1:])
	id := sha256.Sum256(raw)
	out := map[string]string{"tx_bytes": base64.StdEncoding.EncodeToString(raw), "txhash": strings.ToUpper(hex.EncodeToString(id[:])), "timeout_height": strconv.FormatUint(timeout, 10)}
	b, e := json.Marshal(out)
	return string(b), e
}
