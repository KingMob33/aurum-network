package app

import (
    "crypto/sha256"
    "encoding/base64"
    "encoding/hex"
    "encoding/json"
    "os"
    "strings"
    "testing"

    "github.com/cosmos/gogoproto/proto"
    "github.com/cosmos/cosmos-sdk/crypto/keys/secp256k1"
    "github.com/cosmos/cosmos-sdk/types/bech32"
    "github.com/cosmos/cosmos-sdk/types/tx"
    bank "github.com/cosmos/cosmos-sdk/x/bank/types"
    stake "github.com/cosmos/cosmos-sdk/x/staking/types"
    distr "github.com/cosmos/cosmos-sdk/x/distribution/types"
)

func TestAurumMobileSDKInterop(t *testing.T) {
    path := os.Getenv("AURUM_AUDIT_FIXTURES")
    if path == "" { t.Skip("Audit fixture path not configured") }

    data, err := os.ReadFile(path)
    if err != nil { t.Fatal(err) }

    var fixtures map[string]map[string]string
    if err = json.Unmarshal(data,&fixtures); err != nil { t.Fatal(err) }
    if len(fixtures) != 5 { t.Fatal("Expected five fixtures") }

    from := "aur19rl4cm2hmr8afy4kldpxz3fka4jguq0a69v8uw"
    to := "aur19wx4kydjyk36lkngeavqua60mhvvrudzly6rnt"
    src := "aurvaloper1vl2pkk7qpppw2cps8rvge4sd82pyum6enlwke9"
    dst := "aurvaloper1j77ztts05pwvaqqp7rg9y8qgam6jszruv67423"

    for _, op := range []string{"send","delegate","undelegate","redelegate","claim"} {
        t.Run(op,func(t *testing.T) {
            need := func(ok bool, label string) {
                t.Helper()
                if !ok { t.Fatal(label) }
            }
            decode := func(b []byte, m proto.Message) {
                t.Helper()
                if e := proto.Unmarshal(b,m); e != nil { t.Fatal(e) }
            }

            f := fixtures[op]
            raw, err := base64.StdEncoding.DecodeString(f["tx_bytes"])
            if err != nil { t.Fatal(err) }

            hash := sha256.Sum256(raw)
            need(strings.ToUpper(hex.EncodeToString(hash[:])) == f["txhash"],"TXID")

            var envelope tx.TxRaw
            decode(raw,&envelope)
            need(len(envelope.Signatures)==1,"Signature count")
            need(len(envelope.Signatures[0])==64,"Signature size")

            var body tx.TxBody
            var auth tx.AuthInfo

            decode(envelope.BodyBytes,&body)
            decode(envelope.AuthInfoBytes,&auth)

            need(len(body.Messages)==1,"Message count")
            need(body.TimeoutHeight==80030 && f["timeout_height"]=="80030","Timeout")
            need(body.Memo=="","Unexpected memo")
            need(len(body.ExtensionOptions)==0 && len(body.NonCriticalExtensionOptions)==0,"Extensions")

            need(len(auth.SignerInfos)==1,"Signer count")
            signer := auth.SignerInfos[0]
            need(signer.Sequence==5,"Sequence")
            need(signer.PublicKey!=nil,"Missing public key")
            need(signer.PublicKey.TypeUrl=="/cosmos.crypto.secp256k1.PubKey","Public key type")
            need(signer.ModeInfo!=nil && signer.ModeInfo.GetSingle()!=nil,"Sign mode")
            need(int(signer.ModeInfo.GetSingle().Mode)==1,"SIGN_MODE_DIRECT")

            var pub secp256k1.PubKey
            decode(signer.PublicKey.Value,&pub)

            address, err := bech32.ConvertAndEncode("aur",pub.Address())
            need(err==nil && address==from,"SDK public address")

            need(auth.Fee!=nil && len(auth.Fee.Amount)==1,"Fee")
            need(auth.Fee.Amount[0].Denom=="uaur","Fee denomination")
            need(auth.Fee.Amount[0].Amount.String()=="10000","Fee amount")
            need(auth.Fee.Payer=="" && auth.Fee.Granter=="","Unexpected fee payer")

            gas := uint64(400000)
            if op=="send" { gas=200000 }
            need(auth.Fee.GasLimit==gas,"Gas limit")

            msg := body.Messages[0]

            switch op {
            case "send":
                need(msg.TypeUrl=="/cosmos.bank.v1beta1.MsgSend","Message type")
                var m bank.MsgSend
                decode(msg.Value,&m)
                need(m.FromAddress==from && m.ToAddress==to,"Transfer addresses")
                need(len(m.Amount)==1 && m.Amount[0].Denom=="uaur" && m.Amount[0].Amount.String()=="100000000","Transfer amount")

            case "delegate":
                need(msg.TypeUrl=="/cosmos.staking.v1beta1.MsgDelegate","Message type")
                var m stake.MsgDelegate
                decode(msg.Value,&m)
                need(m.DelegatorAddress==from && m.ValidatorAddress==src,"Delegate addresses")
                need(m.Amount.Denom=="uaur" && m.Amount.Amount.String()=="100000000","Delegate amount")

            case "undelegate":
                need(msg.TypeUrl=="/cosmos.staking.v1beta1.MsgUndelegate","Message type")
                var m stake.MsgUndelegate
                decode(msg.Value,&m)
                need(m.DelegatorAddress==from && m.ValidatorAddress==src,"Undelegate addresses")
                need(m.Amount.Denom=="uaur" && m.Amount.Amount.String()=="100000000","Undelegate amount")

            case "redelegate":
                need(msg.TypeUrl=="/cosmos.staking.v1beta1.MsgBeginRedelegate","Message type")
                var m stake.MsgBeginRedelegate
                decode(msg.Value,&m)
                need(m.DelegatorAddress==from && m.ValidatorSrcAddress==src && m.ValidatorDstAddress==dst,"Redelegate addresses")
                need(m.Amount.Denom=="uaur" && m.Amount.Amount.String()=="100000000","Redelegate amount")

            case "claim":
                need(msg.TypeUrl=="/cosmos.distribution.v1beta1.MsgWithdrawDelegatorReward","Message type")
                var m distr.MsgWithdrawDelegatorReward
                decode(msg.Value,&m)
                need(m.DelegatorAddress==from && m.ValidatorAddress==src,"Reward addresses")
            }

            doc := &tx.SignDoc{
                BodyBytes: envelope.BodyBytes,
                AuthInfoBytes: envelope.AuthInfoBytes,
                ChainId: "aurum-testnet-2",
                AccountNumber: 13,
            }

            verify := func() bool {
                b, err := proto.Marshal(doc)
                if err != nil { t.Fatal(err) }
                return pub.VerifySignature(b,envelope.Signatures[0])
            }

            need(verify(),"SDK rejected Android signature")

            doc.ChainId="aurum-wrong-chain"
            need(!verify(),"Wrong chain signature accepted")
            doc.ChainId="aurum-devnet-4"
            need(!verify(),"Devnet 4 replay accepted")
            doc.ChainId="aurum-testnet-2"

            doc.AccountNumber=14
            need(!verify(),"Wrong account signature accepted")
            doc.AccountNumber=13

            body.TimeoutHeight++
            doc.BodyBytes,err=proto.Marshal(&body)
            if err!=nil { t.Fatal(err) }
            need(!verify(),"Modified transaction accepted")

            t.Log("SDK decode, signature and four negative checks: PASS")
        })
    }
}