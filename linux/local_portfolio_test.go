package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type localTestTransport func(*http.Request) (*http.Response, error)

func (f localTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLocalHistoryFeeAccounting(t *testing.T) {
	const address = "synthetic-wallet"
	raw := []byte("synthetic transaction")
	var tx localTx
	tx.Raw = raw
	tx.Hash = fmt.Sprintf("%X", sha256.Sum256(raw))
	tx.Height = "123"
	code := uint32(0)
	tx.Result.Code = &code
	const events = `[{"type":"coin_spent","attributes":[{"key":"spender","value":"synthetic-wallet"},{"key":"amount","value":"10000uaur"}]},{"type":"tx","attributes":[{"key":"fee_payer","value":"synthetic-wallet"},{"key":"fee","value":"10000uaur"}]},{"type":"coin_spent","attributes":[{"key":"spender","value":"synthetic-wallet"},{"key":"amount","value":"100000uaur"}]},{"type":"transfer","attributes":[{"key":"sender","value":"synthetic-wallet"},{"key":"amount","value":"100000uaur"}]},{"type":"coin_received","attributes":[{"key":"receiver","value":"synthetic-wallet"},{"key":"amount","value":"500uaur"}]}]`
	if e := json.Unmarshal([]byte(events), &tx.Result.Events); e != nil {
		t.Fatal(e)
	}
	row, e := localHistoryRow(tx, address)
	if e != nil {
		t.Fatal(e)
	}
	if row.Sent != "110000" || row.Fee != "10000" || row.Received != "500" {
		t.Fatalf("Unexpected amounts: %+v", row)
	}
	tx.Hash = strings.Repeat("A", 64)
	if _, e := localHistoryRow(tx, address); e == nil {
		t.Fatal("Bad hash accepted")
	}
}

func TestLocalReadHeight(t *testing.T) {
	c := &http.Client{Transport: localTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != localREST || r.Method != "GET" || r.Header.Get("x-cosmos-block-height") != "123" {
			t.Fatal("Wrong local request")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"X-Cosmos-Block-Height": []string{"124"}}, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})}
	var out map[string]any
	if e := localReadJSON(context.Background(), c, localREST, "/test", "123", &out); e == nil {
		t.Fatal("Mixed heights accepted")
	}
	if e := localReadJSON(context.Background(), c, "example.com", "/test", "123", &out); e == nil {
		t.Fatal("Nonlocal host accepted")
	}
}

func TestLocalHistoryDedup(t *testing.T) {
	raw := []byte("synthetic transaction")
	hash := fmt.Sprintf("%X", sha256.Sum256(raw))
	tx := localTx{Hash: hash, Height: "123", Raw: raw}
	code := uint32(0)
	tx.Result.Code = &code
	payload, e := json.Marshal(map[string]any{"result": map[string]any{"txs": []localTx{tx}, "total_count": "1"}})
	if e != nil {
		t.Fatal(e)
	}
	calls := 0
	c := &http.Client{Transport: localTestTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != localRPC || r.URL.Path != "/tx_search" || !strings.Contains(r.URL.Query().Get("query"), "tx.height <= 123") {
			t.Fatal("Unbounded query")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(payload)))}, nil
	})}
	h, e := localHistoryAt(context.Background(), c, "synthetic-wallet", "123")
	if e != nil {
		t.Fatal(e)
	}
	if calls != 3 || len(h.Rows) != 1 || *h.Limited {
		t.Fatal("Deduplication failed")
	}
}
