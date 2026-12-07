package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
)

func TestRegistryACL(t *testing.T) {
	p1, err := peer.Decode(
		"12D3KooWL2TqbRAV9WeLZf5yKv9ZYC4uhzFVnMF89rCYYp8LomKD",
	)
	if err != nil {
		t.Fatal(err)
	}

	p2, err := peer.Decode(
		"12D3KooWGTd1c2HBi5jZnV5MJmFj293TRgJbTSmAVcAw9qyyZymo",
	)
	if err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(t.TempDir(), "registry.json")
	acl := RegistryACL{Path: path}

	write := func(entries map[string]int64) {
		raw, err := json.Marshal(entries)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}

	now := time.Now().Unix()

	t.Run("MissingRegistry", func(t *testing.T) {
		if acl.AllowReserve(p1, nil) {
			t.Fatal("Missing registry accepted")
		}
	})

	t.Run("AuthorizedPeer", func(t *testing.T) {
		write(map[string]int64{
			p1.String(): now + 3600,
		})
		if !acl.AllowReserve(p1, nil) {
			t.Fatal("Authorized peer rejected")
		}
	})

	t.Run("UnknownPeer", func(t *testing.T) {
		if acl.AllowReserve(p2, nil) {
			t.Fatal("Unknown peer accepted")
		}
	})

	t.Run("DynamicRegistration", func(t *testing.T) {
		write(map[string]int64{
			p1.String(): now + 3600,
			p2.String(): now + 3600,
		})
		if !acl.AllowConnect(p1, nil, p2) {
			t.Fatal("Connection rejected")
		}
	})

	t.Run("ExpiredIdentity", func(t *testing.T) {
		write(map[string]int64{
			p1.String(): now - 60,
			p2.String(): now + 3600,
		})
		if acl.AllowReserve(p1, nil) ||
			acl.AllowConnect(p1, nil, p2) {
			t.Fatal("Expired identity accepted")
		}
	})

	t.Run("CorruptedRegistry", func(t *testing.T) {
		if err := os.WriteFile(
			path, []byte("invalid"), 0600,
		); err != nil {
			t.Fatal(err)
		}
		if acl.AllowReserve(p1, nil) {
			t.Fatal("Corrupted registry accepted")
		}
	})
}
