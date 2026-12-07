package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"time"

	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/core/protocol"
	"github.com/libp2p/go-libp2p/p2p/protocol/circuitv2/client"
	ma "github.com/multiformats/go-multiaddr"
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func node(path string) host.Host {
	raw, err := os.ReadFile(path)
	check(err)

	key, err := crypto.UnmarshalPrivateKey(raw)
	check(err)

	h, err := libp2p.New(
		libp2p.Identity(key),
		libp2p.EnableRelay(),
		libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"),
	)
	check(err)
	return h
}

func main() {
	if len(os.Args) != 2 {
		log.Fatal("Relay address required")
	}

	ctx, cancel := context.WithTimeout(
		context.Background(), 30*time.Second,
	)
	defer cancel()

	ctx = network.WithAllowLimitedConn(ctx, "aurum-test")

	a := node("test-client.key")
	defer a.Close()

	b := node("test-client2.key")
	defer b.Close()

	addr, err := ma.NewMultiaddr(os.Args[1])
	check(err)

	relay, err := peer.AddrInfoFromP2pAddr(addr)
	check(err)

	for _, h := range []host.Host{a, b} {
		check(h.Connect(ctx, *relay))
		_, err := client.Reserve(ctx, h, *relay)
		check(err)
		fmt.Println("RESERVATION OK:", h.ID())
	}

	pid := protocol.ID("/aurum/test-chat/0.2")

	b.SetStreamHandler(pid, func(s network.Stream) {
		defer s.Close()
		s.SetDeadline(time.Now().Add(10 * time.Second))

		buf := make([]byte, len("HELLO AURUM"))
		if _, err := io.ReadFull(s, buf); err != nil {
			s.Reset()
			return
		}

		fmt.Println("B RECEIVED:", string(buf))

		if string(buf) != "HELLO AURUM" {
			s.Reset()
			return
		}

		io.WriteString(s, "AURUM ONLINE")
	})

	circuit := addr.Encapsulate(
		ma.StringCast("/p2p-circuit"),
	)

	check(a.Connect(ctx, peer.AddrInfo{
		ID:    b.ID(),
		Addrs: []ma.Multiaddr{circuit},
	}))

	s, err := a.NewStream(ctx, b.ID(), pid)
	check(err)
	defer s.Close()

	route := s.Conn().RemoteMultiaddr().String()

	fmt.Println("ROUTE:", route)

	if !strings.Contains(route, "/p2p-circuit") {
		log.Fatal("FAIL: connection is not relayed")
	}

	check(s.SetDeadline(time.Now().Add(10 * time.Second)))

	_, err = io.WriteString(s, "HELLO AURUM")
	check(err)

	buf := make([]byte, len("AURUM ONLINE"))
	_, err = io.ReadFull(s, buf)
	check(err)

	fmt.Println("A RECEIVED:", string(buf))

	if string(buf) != "AURUM ONLINE" {
		log.Fatal("Unexpected reply")
	}

	fmt.Println("BIDIRECTIONAL RELAY TEST: PASS")
}
