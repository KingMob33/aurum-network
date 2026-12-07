package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"regexp"
	"time"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	cryptocodec "github.com/cosmos/cosmos-sdk/crypto/codec"
	"github.com/cosmos/cosmos-sdk/crypto/keyring"
	"github.com/cosmos/cosmos-sdk/crypto/keys/secp256k1"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/tx/signing"
)

const chain = "aurum-testnet-2"
const genesis = "cfc0e1d7630db99a12ea6b6504e541aa0eaf6b51a1213d15685e42e77ca2af45"
const domain = "AURUM-CHAT-IDENTITY-V1\n"

type Identity struct {
	Version   int    `json:"version"`
	Network   string `json:"network"`
	Genesis   string `json:"genesis"`
	Wallet    string `json:"wallet"`
	PeerID    string `json:"peer_id"`
	IssuedAt  int64  `json:"issued_at"`
	ExpiresAt int64  `json:"expires_at"`
	Nonce     string `json:"nonce"`
}

type Certificate struct {
	Identity  Identity `json:"identity"`
	PublicKey []byte   `json:"public_key"`
	Signature []byte   `json:"signature"`
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func signBytes(id Identity) []byte {
	raw, err := json.Marshal(id)
	check(err)
	return append([]byte(domain), raw...)
}

func validPeer(p string) bool {
	return regexp.MustCompile(
		`^12D3KooW[1-9A-HJ-NP-Za-km-z]{44}$`,
	).MatchString(p)
}

func verify(c Certificate) error {
	return verifyAt(c, time.Now().Unix(), false)
}

// Historical verification authenticates a stored identity, not permission to chat.
func verifyAt(c Certificate, now int64, historical bool) error {
	id := c.Identity

	if id.Version != 1 ||
		id.Network != chain ||
		id.Genesis != genesis {
		return fmt.Errorf("Wrong identity network")
	}

	if !validPeer(id.PeerID) {
		return fmt.Errorf("Invalid Peer ID")
	}

	if id.IssuedAt <= 0 ||
		id.IssuedAt > now+60 ||
		(!historical && id.ExpiresAt <= now) ||
		id.ExpiresAt <= id.IssuedAt ||
		id.ExpiresAt-id.IssuedAt > 86400*30 {
		return fmt.Errorf("Invalid certificate lifetime")
	}

	nonce, err := hex.DecodeString(id.Nonce)
	if err != nil || len(nonce) != 32 {
		return fmt.Errorf("Invalid nonce")
	}

	if len(c.PublicKey) != 33 ||
		len(c.Signature) != 64 {
		return fmt.Errorf("Invalid cryptographic data")
	}

	pub := &secp256k1.PubKey{Key: c.PublicKey}
	address := sdk.AccAddress(pub.Address()).String()

	if address != id.Wallet {
		return fmt.Errorf("Wallet address mismatch")
	}

	if !pub.VerifySignature(signBytes(id), c.Signature) {
		return fmt.Errorf("Invalid wallet signature")
	}

	return nil
}

func main() {
	cfg := sdk.GetConfig()
	cfg.SetBech32PrefixForAccount("aur", "aurpub")

	home := flag.String("home", "", "Keyring directory")
	name := flag.String("name", "", "Wallet name")
	wallet := flag.String("wallet", "", "Expected wallet address")
	peerID := flag.String("peer", "", "Chat Peer ID")
	out := flag.String("out", "identity.json", "Certificate output")
	verifyFile := flag.String("verify", "", "Verify certificate")
	historicalFile := flag.String("verify-historical", "", "Verify stored identity signature; expiry does not authorize communication")
	flag.Parse()

	if *historicalFile != "" && (*verifyFile != "" || *home != "" || *name != "" || *wallet != "" || *peerID != "" || flag.NArg() != 0) {
		log.Fatal("Conflicting historical verification arguments")
	}
	if *verifyFile != "" || *historicalFile != "" {
		path := *verifyFile
		historical := *historicalFile != ""
		if historical {
			path = *historicalFile
		}
		raw, err := os.ReadFile(path)
		check(err)

		var c Certificate
		check(json.Unmarshal(raw, &c))
		check(verifyAt(c, time.Now().Unix(), historical))
		if historical {
			fmt.Println("HISTORICAL SIGNATURE: VALID")
		} else {
			fmt.Println("SIGNATURE: VALID")
		}
		fmt.Println("Wallet:", c.Identity.Wallet)
		fmt.Println("Peer:", c.Identity.PeerID)
		fmt.Println("Network:", c.Identity.Network)
		return
	}

	if *home == "" || *name == "" ||
		*wallet == "" || !validPeer(*peerID) {
		log.Fatal("Required: -home -name -wallet -peer")
	}

	registry := codectypes.NewInterfaceRegistry()
	cryptocodec.RegisterInterfaces(registry)
	cdc := codec.NewProtoCodec(registry)

	kr, err := keyring.New(
		sdk.KeyringServiceName(),
		keyring.BackendFile,
		*home,
		os.Stdin,
		cdc,
	)
	check(err)

	record, err := kr.Key(*name)
	check(err)

	address, err := record.GetAddress()
	check(err)

	if address.String() != *wallet {
		log.Fatal("Unexpected wallet address")
	}

	nonce := make([]byte, 32)
	_, err = rand.Read(nonce)
	check(err)

	now := time.Now()

	id := Identity{
		Version:   1,
		Network:   chain,
		Genesis:   genesis,
		Wallet:    address.String(),
		PeerID:    *peerID,
		IssuedAt:  now.Unix(),
		ExpiresAt: now.Add(30 * 24 * time.Hour).Unix(),
		Nonce:     hex.EncodeToString(nonce),
	}

	fmt.Println("Authorize AURUM Chat identity")
	fmt.Println("Wallet:", id.Wallet)
	fmt.Println("Peer:", id.PeerID)
	fmt.Println("Network:", id.Network)
	fmt.Println("Certificate duration: 30 days")
	fmt.Println("No blockchain transaction")

	fmt.Print("Type AUTHORIZE to continue: ")

	var confirmation string
	_, err = fmt.Scanln(&confirmation)
	check(err)

	if confirmation != "AUTHORIZE" {
		log.Fatal("Authorization cancelled")
	}

	sig, pub, err := kr.Sign(
		*name,
		signBytes(id),
		signing.SignMode_SIGN_MODE_UNSPECIFIED,
	)
	check(err)

	if _, ok := pub.(*secp256k1.PubKey); !ok {
		log.Fatal("Unsupported public key type")
	}

	cert := Certificate{
		Identity:  id,
		PublicKey: pub.Bytes(),
		Signature: sig,
	}

	check(verify(cert))

	raw, err := json.MarshalIndent(cert, "", "  ")
	check(err)

	f, err := os.OpenFile(
		*out,
		os.O_WRONLY|os.O_CREATE|os.O_EXCL,
		0600,
	)
	check(err)

	_, err = f.Write(raw)
	check(err)
	check(f.Close())

	fmt.Println("SIGNATURE: VALID")
	fmt.Println("IDENTITY CERTIFICATE CREATED:", *out)
}
