package main

import (
	"crypto/rand"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/protocol/circuitv2/relay"
	"github.com/libp2p/go-libp2p/p2p/security/noise"
	"github.com/libp2p/go-libp2p/p2p/transport/tcp"
	ma "github.com/multiformats/go-multiaddr"
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

type ACL map[peer.ID]bool

func (a ACL) AllowReserve(p peer.ID, addr ma.Multiaddr) bool {
	return a[p]
}

func (a ACL) AllowConnect(src peer.ID, addr ma.Multiaddr, dest peer.ID) bool {
	return a[src] && a[dest]
}

func loadKey(path string) crypto.PrivKey {
	raw, err := os.ReadFile(path)
	if err == nil {
		k, err := crypto.UnmarshalPrivateKey(raw)
		check(err)
		return k
	}

	if !os.IsNotExist(err) {
		check(err)
	}

	k, _, err := crypto.GenerateEd25519Key(rand.Reader)
	check(err)

	raw, err = crypto.MarshalPrivateKey(k)
	check(err)

	f, err := os.OpenFile(path,
		os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	check(err)
	_, err = f.Write(raw)
	check(err)
	check(f.Close())

	return k
}

func main() {
	listen := flag.String("listen",
		"/ip4/127.0.0.1/tcp/18085", "Listen address")
	key := flag.String("key", "relay.key", "Relay identity")

	registry := flag.String("registry", "",
		"Verified peer registry")
	flag.Parse()

	if *registry == "" {
		log.Fatal("Registry path required")
	}

	acl := RegistryACL{Path: *registry}

	h, err := libp2p.New(
		libp2p.Identity(loadKey(*key)),
		libp2p.ListenAddrStrings(*listen),
		libp2p.Transport(tcp.NewTCPTransport),
		libp2p.Security(noise.ID, noise.New),
	)
	check(err)
	defer h.Close()

	resources := relay.DefaultResources()
	resources.MaxReservations = 32
	resources.MaxCircuits = 8

	service, err := relay.New(h,
		relay.WithACL(acl),
		relay.WithResources(resources))
	check(err)
	defer service.Close()

	fmt.Println("===== AURUM RELAY v0.2 =====")
	fmt.Println("Peer ID:", h.ID())

	for _, addr := range h.Addrs() {
		fmt.Printf("Address: %s/p2p/%s\n", addr, h.ID())
	}

	fmt.Println("Dynamic registry:", *registry)
	fmt.Println("AURUM CIRCUIT RELAY ONLINE")

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
}
