package main

import (
	"net/http"
	"strings"
	"testing"

	engine "aurum.local/chat-p2p"
)

func TestLocalRouting(t *testing.T) {

	phrase, err := engine.NewMnemonic()

	if err != nil {
		t.Fatal(err)
	}

	address, err := engine.WalletAddress(phrase)

	if err != nil {
		t.Fatal(err)
	}

	cases := map[string]string{

		"/status": localRPC,

		"/net_info": localRPC,

		"/cosmos/auth/v1beta1/accounts/" +
			address: localREST,

		"/cosmos/bank/v1beta1/balances/" +
			address +
			"/by_denom?denom=uaur": localREST,

		"/cosmos/tx/v1beta1/txs/" +
			strings.Repeat("A", 64): localREST,
	}

	for path, want := range cases {

		req, err := http.NewRequest(
			http.MethodGet, api+path, nil,
		)

		if err != nil {
			t.Fatal(err)
		}

		host, err := localRoute(req)

		if err != nil || host != want {
			t.Fatal("Incorrect local routing", path)
		}
	}

	for _, path := range []string{

		"/status?unsafe=true",

		"/aurum/v1/history/" + address,

		"/aurum/v1/staking/" + address,

		"/cosmos/auth/v1beta1/accounts/invalid",
	} {

		req, err := http.NewRequest(
			http.MethodGet, api+path, nil,
		)

		if err != nil {
			t.Fatal(err)
		}

		if _, err := localRoute(req); err == nil {
			t.Fatal("Unexpected route accepted", path)
		}
	}

	req, err := http.NewRequest(
		http.MethodGet,
		"https://example.com/status",
		nil,
	)

	if err != nil {
		t.Fatal(err)
	}

	if _, err := localRoute(req); err == nil {
		t.Fatal("External endpoint accepted")
	}
}

func TestLocalBroadcastRouting(t *testing.T) {

	// Synthetic request only. No network submission.
	req, err := http.NewRequest(
		http.MethodPost,
		api+"/cosmos/tx/v1beta1/txs",
		strings.NewReader("{}"),
	)

	if err != nil {
		t.Fatal(err)
	}

	req.Header.Set(
		"Content-Type", "application/json",
	)

	host, err := localRoute(req)

	if err != nil || host != localREST {
		t.Fatal("Local broadcast routing failed")
	}

	req.Method = http.MethodPut

	if _, err := localRoute(req); err == nil {
		t.Fatal("Unexpected method accepted")
	}
}

func TestBackendIdentity(t *testing.T) {

	client := newLocalClient()

	if expectedBackendNodeID(client) != localNodeID {
		t.Fatal("Local identity mismatch")
	}

	if _, err := newBackend("invalid"); err == nil {
		t.Fatal("Invalid backend accepted")
	}
}
