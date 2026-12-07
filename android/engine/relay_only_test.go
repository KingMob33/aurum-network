package engine

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/protocol/circuitv2/client"
	relayservice "github.com/libp2p/go-libp2p/p2p/protocol/circuitv2/relay"
	"github.com/libp2p/go-libp2p/p2p/security/noise"
	"github.com/libp2p/go-libp2p/p2p/transport/tcp"
	ma "github.com/multiformats/go-multiaddr"
)

func TestRelayOnlyLocal(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	newServer := func() host.Host {
		h, err := libp2p.New(libp2p.ListenAddrStrings("/ip4/127.0.0.1/tcp/0"), libp2p.Transport(tcp.NewTCPTransport), libp2p.Security(noise.ID, noise.New))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { h.Close() })
		return h
	}
	r := newServer()
	rs, err := relayservice.New(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rs.Close() })
	ri := peer.AddrInfo{ID: r.ID(), Addrs: r.Addrs()}
	relayAddr, err := ma.NewMultiaddr(r.Addrs()[0].String() + "/p2p/" + r.ID().String())
	if err != nil {
		t.Fatal(err)
	}
	g, err := newRelayOnlyGater(relayAddr)
	if err != nil {
		t.Fatal(err)
	}
	newClient := func() host.Host {
		h, err := libp2p.New(libp2p.NoListenAddrs, libp2p.EnableRelay(), libp2p.Transport(tcp.NewTCPTransport), libp2p.Security(noise.ID, noise.New), libp2p.ConnectionGater(g), libp2p.AddrsFactory(noAdvertisedAddrs))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { h.Close() })
		return h
	}
	a, b := newClient(), newClient()
	direct := newServer()
	if g.InterceptAddrDial(direct.ID(), direct.Addrs()[0]) {
		t.Fatal("direct address allowed")
	}
	if g.InterceptAddrDial(r.ID(), direct.Addrs()[0]) {
		t.Fatal("wrong relay endpoint allowed")
	}
	wrong, err := ma.NewMultiaddr(direct.Addrs()[0].String() + "/p2p/" + direct.ID().String() + "/p2p-circuit")
	if err != nil {
		t.Fatal(err)
	}
	if g.InterceptAddrDial(b.ID(), wrong) {
		t.Fatal("unapproved relay allowed")
	}
	if err := a.Connect(ctx, peer.AddrInfo{ID: direct.ID(), Addrs: direct.Addrs()}); err == nil {
		t.Fatal("direct connection succeeded")
	}
	t.Log("Direct contact and wrong relay endpoint rejected")
	for _, h := range []host.Host{a, b} {
		if err := h.Connect(ctx, ri); err != nil {
			t.Fatal(err)
		}
		if _, err := client.Reserve(ctx, h, ri); err != nil {
			t.Fatal(err)
		}
		if len(h.Addrs()) != 0 {
			t.Fatal("client advertises addresses")
		}
	}
	b.SetStreamHandler("/aurum/test/relay-only", func(s network.Stream) {
		defer s.Close()
		if !isCircuit(s.Conn().RemoteMultiaddr()) {
			s.Reset()
			return
		}
		io.WriteString(s, "OK")
	})
	route, err := ma.NewMultiaddr(relayAddr.String() + "/p2p-circuit/p2p/" + b.ID().String())
	if err != nil {
		t.Fatal(err)
	}
	dest, err := peer.AddrInfoFromP2pAddr(route)
	if err != nil {
		t.Fatal(err)
	}
	ctx = network.WithAllowLimitedConn(ctx, "relay-only-test")
	if err := a.Connect(ctx, *dest); err != nil {
		t.Fatal(err)
	}
	s, err := a.NewStream(ctx, b.ID(), "/aurum/test/relay-only")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !isCircuit(s.Conn().RemoteMultiaddr()) {
		t.Fatal("non-circuit stream")
	}
	if err := s.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	reply, err := io.ReadAll(io.LimitReader(s, 16))
	if err != nil || string(reply) != "OK" {
		t.Fatalf("relay message failed: %q %v", reply, err)
	}
	t.Log("Circuit message received; no advertised client addresses")
}
