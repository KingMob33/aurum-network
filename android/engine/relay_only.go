package engine

import (
	"errors"

	"github.com/libp2p/go-libp2p/core/connmgr"
	"github.com/libp2p/go-libp2p/core/control"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
)

// Only the configured relay may be reached directly. Other peers must use a circuit.
// The client has no direct listeners; it never advertises its own transport addresses.
type relayOnlyGater struct {
	relay     peer.ID
	transport string
	circuit   string
}

var _ connmgr.ConnectionGater = (*relayOnlyGater)(nil)

func newRelayOnlyGater(addr ma.Multiaddr) (*relayOnlyGater, error) {
	info, err := peer.AddrInfoFromP2pAddr(addr)
	if err != nil {
		return nil, err
	}
	if len(info.Addrs) != 1 {
		return nil, errors.New("one explicit relay transport required")
	}
	transport := info.Addrs[0].String()
	// Pin a numeric IPv4/TCP endpoint. No DNS resolution or alternative transports.
	protocols := info.Addrs[0].Protocols()
	if len(protocols) != 2 || protocols[0].Code != ma.P_IP4 || protocols[1].Code != ma.P_TCP {
		return nil, errors.New("relay must use explicit IPv4/TCP")
	}
	return &relayOnlyGater{relay: info.ID, transport: transport, circuit: addr.String() + "/p2p-circuit"}, nil
}

func noAdvertisedAddrs(_ []ma.Multiaddr) []ma.Multiaddr { return nil }

func isCircuit(addr ma.Multiaddr) bool {
	for _, p := range addr.Protocols() {
		if p.Code == ma.P_CIRCUIT {
			return true
		}
	}
	return false
}

func (g *relayOnlyGater) InterceptPeerDial(p peer.ID) bool { return p != "" }

func (g *relayOnlyGater) InterceptAddrDial(p peer.ID, addr ma.Multiaddr) bool {
	s := addr.String()
	if p == g.relay {
		return s == g.transport
	}
	return p != "" && (s == g.circuit || s == g.circuit+"/p2p/"+p.String())
}

func (g *relayOnlyGater) InterceptAccept(c network.ConnMultiaddrs) bool {
	return isCircuit(c.RemoteMultiaddr())
}

func (g *relayOnlyGater) allowSecured(p peer.ID, addr ma.Multiaddr) bool {
	if p == g.relay {
		return addr.String() == g.transport
	}
	// Circuit transport reports a relay path. Its underlying direct transport
	// is already constrained by InterceptAddrDial and the absence of listeners.
	return p != "" && isCircuit(addr)
}

func (g *relayOnlyGater) InterceptSecured(d network.Direction, p peer.ID, c network.ConnMultiaddrs) bool {
	if d == network.DirInbound && !isCircuit(c.RemoteMultiaddr()) {
		return false
	}
	return g.allowSecured(p, c.RemoteMultiaddr())
}

func (g *relayOnlyGater) InterceptUpgraded(c network.Conn) (bool, control.DisconnectReason) {
	return g.InterceptSecured(c.Stat().Direction, c.RemotePeer(), c), 0
}
