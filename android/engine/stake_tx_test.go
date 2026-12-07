package engine

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"google.golang.org/protobuf/encoding/protowire"
	"strings"
	"testing"
)

func TestStakeOperations(t *testing.T) {
	from := "aur19rl4cm2hmr8afy4kldpxz3fka4jguq0a69v8uw"
	src := "aurvaloper1vl2pkk7qpppw2cps8rvge4sd82pyum6enlwke9"
	dst := "aurvaloper1j77ztts05pwvaqqp7rg9y8qgam6jszruv67423"
	k, e := walletKey(testMnemonic)
	if e != nil {
		t.Fatal(e)
	}
	defer k.Zero()
	pub := k.PubKey().SerializeCompressed()
	for _, op := range []string{"delegate", "undelegate", "redelegate", "claim"} {
		t.Run(op, func(t *testing.T) {
			dest, a := "", "100000000"
			if op == "redelegate" {
				dest = dst
			}
			if op == "claim" {
				a = "0"
			}
			rawJSON, e := SignStake(testMnemonic, op, from, src, dest, a, "13", "5", "80000")
			if e != nil {
				t.Fatal(e)
			}
			var out map[string]string
			if e = json.Unmarshal([]byte(rawJSON), &out); e != nil {
				t.Fatal(e)
			}
			if out["timeout_height"] != "80030" {
				t.Fatal("timeout")
			}
			raw, e := base64.StdEncoding.DecodeString(out["tx_bytes"])
			if e != nil {
				t.Fatal(e)
			}
			kind, msg, e := stakingMessage(op, from, src, dest, a)
			if e != nil {
				t.Fatal(e)
			}
			body, auth := stakingParts(kind, msg, pub, 5, 80030)
			if len(raw) < 64 || !bytes.Equal(raw, transferRaw(body, auth, raw[len(raw)-64:])) {
				t.Fatal("raw")
			}
			verifyTransferSignature(t, pub, transferSignDoc(body, auth, 13), raw[len(raw)-64:])
			h := sha256.Sum256(raw)
			if strings.ToUpper(hex.EncodeToString(h[:])) != out["txhash"] {
				t.Fatal("hash")
			}
			// Independent wire-field check against the SDK proto: field 1 sender, 2 source,
			// 3 coin (delegate/undelegate) or destination, 4 coin (redelegate).
			fields := map[protowire.Number][]byte{}
			for len(msg) > 0 {
				n, typ, l := protowire.ConsumeTag(msg)
				if l < 0 || typ != protowire.BytesType {
					t.Fatal("tag")
				}
				v, l2 := protowire.ConsumeBytes(msg[l:])
				if l2 < 0 {
					t.Fatal("bytes")
				}
				fields[n] = v
				msg = msg[l+l2:]
			}
			if string(fields[1]) != from || string(fields[2]) != src {
				t.Fatal("address fields")
			}
			switch op {
			case "claim":
				if len(fields) != 2 || kind != "/cosmos.distribution.v1beta1.MsgWithdrawDelegatorReward" {
					t.Fatal("claim fields")
				}
			case "redelegate":
				if len(fields) != 4 || string(fields[3]) != dst || !bytes.Equal(fields[4], txCoin(a)) {
					t.Fatal("redelegate fields")
				}
			default:
				if len(fields) != 3 || !bytes.Equal(fields[3], txCoin(a)) {
					t.Fatal("coin fields")
				}
			}
		})
	}
	for _, x := range [][4]string{{"delegate", src, "", "0"}, {"delegate", src, dst, "1"}, {"redelegate", src, src, "1"}, {"undelegate", src[:len(src)-1] + "q", "", "1"}, {"claim", src, "", "1"}, {"other", src, "", "1"}} {
		if _, e := SignStake(testMnemonic, x[0], from, x[1], x[2], x[3], "13", "5", "80000"); e == nil {
			t.Fatalf("accepted invalid %v", x)
		}
	}
}
