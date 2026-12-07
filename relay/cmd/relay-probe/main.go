package main

import (
	"context"
	"crypto/rand"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/protocol/circuitv2/client"
	ma "github.com/multiformats/go-multiaddr"
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func main() {
	path := flag.String("key", "probe.key", "Peer key")
	target := flag.String("relay", "", "Relay address")
	flag.Parse()

	raw, err := os.ReadFile(*path)

	if os.IsNotExist(err) {
		k, _, err := crypto.GenerateEd25519Key(rand.Reader)
		check(err)
		raw, err = crypto.MarshalPrivateKey(k)
		check(err)
		check(os.WriteFile(*path, raw, 0600))
	} else {
		check(err)
	}

	k, err := crypto.UnmarshalPrivateKey(raw)
	check(err)

	id, err := peer.IDFromPrivateKey(k)
	check(err)
	fmt.Println("PEER ID:", id)

	if *target == "" {
		return
	}

	h, err := libp2p.New(
		libp2p.Identity(k),
		libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"),
	)
	check(err)
	defer h.Close()

	addr, err := ma.NewMultiaddr(*target)
	check(err)

	info, err := peer.AddrInfoFromP2pAddr(addr)
	check(err)

	ctx, cancel := context.WithTimeout(
		context.Background(), 15*time.Second,
	)
	defer cancel()

	check(h.Connect(ctx, *info))
	fmt.Println("TCP/P2P CONNECTED")

	res, err := client.Reserve(ctx, h, *info)
	check(err)

	fmt.Println("RESERVATION ACCEPTED")
	fmt.Println("Expires:", res.Expiration)
}
