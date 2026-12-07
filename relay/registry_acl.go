package main

import (
	"encoding/json"
	"io"
	"os"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
)

const maxRegistrySize = 65536

type RegistryACL struct {
	Path string
}

func (a RegistryACL) load() map[string]int64 {
	f, err := os.Open(a.Path)
	if err != nil {
		return nil
	}
	defer f.Close()

	raw, err := io.ReadAll(
		io.LimitReader(f, maxRegistrySize+1),
	)

	if err != nil || len(raw) > maxRegistrySize {
		return nil
	}

	var entries map[string]int64

	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil
	}

	return entries
}

func (a RegistryACL) AllowReserve(
	p peer.ID, addr ma.Multiaddr,
) bool {
	return a.load()[p.String()] > time.Now().Unix()
}

func (a RegistryACL) AllowConnect(
	src peer.ID, addr ma.Multiaddr, dest peer.ID,
) bool {
	entries := a.load()
	now := time.Now().Unix()

	return entries[src.String()] > now &&
		entries[dest.String()] > now
}
