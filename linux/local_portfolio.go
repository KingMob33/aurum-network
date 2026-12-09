package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// All URLs here are constructed from fixed loopback endpoints, never from a
// response or user-supplied URL. Use the underlying proxy-free transport.
func localPortfolioClient(client *http.Client) (*http.Client, bool) {
	if client == nil {
		return nil, false
	}
	t, ok := client.Transport.(*localNodeTransport)
	if !ok {
		return nil, false
	}
	return &http.Client{Transport: t.transport, Timeout: 8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("Redirect rejected") }}, true
}

func localReadJSON(ctx context.Context, c *http.Client, host, path, height string, out any) error {
	if host != localRPC && host != localREST {
		return errors.New("Nonlocal endpoint rejected")
	}
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return errors.New("Invalid local path")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+host+path, nil)
	if err != nil {
		return err
	}
	if req.URL.Host != host {
		return errors.New("Invalid local host")
	}
	if height != "" {
		req.Header.Set("x-cosmos-block-height", height)
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Local query %s: HTTP %d", req.URL.Path, resp.StatusCode)
	}
	if height != "" && resp.Header.Get("x-cosmos-block-height") != height {
		return errors.New("Staking snapshot height mismatch")
	}
	const limit = 4 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	if len(b) > limit {
		return errors.New("Local response too large")
	}
	return json.Unmarshal(b, out)
}

type localPage struct {
	Next *string `json:"next_key"`
}

func completeLocalPage(p *localPage) bool { return p != nil && (p.Next == nil || *p.Next == "") }

type localCoin struct {
	Denom  string `json:"denom"`
	Amount string `json:"amount"`
}

func localUnits(s string) (uint64, error) {
	n, e := canonicalNumber(s)
	if e != nil || n > maxUnits {
		return 0, errors.New("Invalid local token amount")
	}
	return n, nil
}
func localSum(a, b uint64) (uint64, error) {
	if a > maxUnits || b > maxUnits-a {
		return 0, errors.New("Local amount overflow")
	}
	return a + b, nil
}
func localReward(coins []localCoin) (*big.Rat, error) {
	if len(coins) == 0 {
		return new(big.Rat), nil
	}
	if len(coins) != 1 || coins[0].Denom != "uaur" {
		return nil, errors.New("Unexpected reward denomination")
	}
	v, e := chainDecimal(coins[0].Amount)
	if e != nil || v.Cmp(new(big.Rat).SetInt(new(big.Int).SetUint64(maxUnits))) > 0 {
		return nil, errors.New("Invalid local reward")
	}
	return v, nil
}

func stakingSnapshotFor(client *http.Client, address string, before uint64) (stakingSnapshot, error) {
	var s stakingSnapshot
	c, local := localPortfolioClient(client)
	if !local {
		err := getJSON(client, "/aurum/v1/staking/"+address, &s)
		return s, err
	}
	if !validSendAddress(address) {
		return s, errors.New("Invalid wallet")
	}
	// Pruning can remove a height while queries are running. Discard the
	// entire attempt, never mix heights, and retry a fresh snapshot once.
	var err error
	for attempt := 0; attempt < 2; attempt++ {
		h, e := getHeight(client)
		if e != nil {
			return s, e
		}
		n, e := canonicalNumber(h)
		if e != nil || n < before || n == 0 {
			return s, errors.New("Local height is stale")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		s, err = localStakingAt(ctx, c, address, h)
		cancel()
		if err == nil {
			return s, nil
		}
	}
	return stakingSnapshot{}, fmt.Errorf("Local staking snapshot unavailable: %w", err)
}

func localStakingAt(ctx context.Context, c *http.Client, address, height string) (stakingSnapshot, error) {
	s := stakingSnapshot{snapshotHeader: snapshotHeader{Chain: chain, Address: address, Height: height}, Validators: []validatorRow{}, Delegations: []stakeRow{}, Rewards: []stakeRow{}, Unbonding: []stakeRow{}}
	var v struct {
		Validators []struct {
			Address     string `json:"operator_address"`
			Status      string `json:"status"`
			Jailed      *bool  `json:"jailed"`
			Tokens      string `json:"tokens"`
			Description struct {
				Moniker string `json:"moniker"`
			} `json:"description"`
			Commission struct {
				Rates struct {
					Rate string `json:"rate"`
				} `json:"commission_rates"`
			} `json:"commission"`
		} `json:"validators"`
		Pagination *localPage `json:"pagination"`
	}
	get := func(path string, out any) error { return localReadJSON(ctx, c, localREST, path, height, out) }
	if e := get("/cosmos/staking/v1beta1/validators?pagination.limit=100", &v); e != nil {
		return s, e
	}
	if !completeLocalPage(v.Pagination) || len(v.Validators) == 0 || len(v.Validators) > 100 {
		return s, errors.New("Incomplete validator list")
	}
	for _, x := range v.Validators {
		if !validValidator(x.Address) {
			return s, errors.New("Invalid validator address")
		}
		s.Validators = append(s.Validators, validatorRow{Address: x.Address, Moniker: x.Description.Moniker, Status: x.Status, Jailed: x.Jailed, Tokens: x.Tokens, Commission: x.Commission.Rates.Rate})
	}
	var d struct {
		Rows []struct {
			Delegation struct {
				Delegator string `json:"delegator_address"`
				Validator string `json:"validator_address"`
			} `json:"delegation"`
			Balance localCoin `json:"balance"`
		} `json:"delegation_responses"`
		Pagination *localPage `json:"pagination"`
	}
	if e := get("/cosmos/staking/v1beta1/delegations/"+address+"?pagination.limit=100", &d); e != nil {
		return s, e
	}
	if !completeLocalPage(d.Pagination) || len(d.Rows) > 100 {
		return s, errors.New("Incomplete delegations")
	}
	var dt, ut uint64
	for _, x := range d.Rows {
		if x.Delegation.Delegator != address || !validValidator(x.Delegation.Validator) || x.Balance.Denom != "uaur" {
			return s, errors.New("Invalid delegation")
		}
		n, e := localUnits(x.Balance.Amount)
		if e != nil {
			return s, e
		}
		dt, e = localSum(dt, n)
		if e != nil {
			return s, e
		}
		s.Delegations = append(s.Delegations, stakeRow{Validator: x.Delegation.Validator, Amount: x.Balance.Amount})
	}
	s.Delegated = strconv.FormatUint(dt, 10)
	var u struct {
		Rows []struct {
			Delegator string `json:"delegator_address"`
			Validator string `json:"validator_address"`
			Entries   []struct {
				Balance    string `json:"balance"`
				Completion string `json:"completion_time"`
			} `json:"entries"`
		} `json:"unbonding_responses"`
		Pagination *localPage `json:"pagination"`
	}
	if e := get("/cosmos/staking/v1beta1/delegators/"+address+"/unbonding_delegations?pagination.limit=100", &u); e != nil {
		return s, e
	}
	if !completeLocalPage(u.Pagination) || len(u.Rows) > 100 {
		return s, errors.New("Incomplete unbonding entries")
	}
	for _, x := range u.Rows {
		if x.Delegator != address || !validValidator(x.Validator) || len(x.Entries) > 7 {
			return s, errors.New("Invalid unbonding entries")
		}
		for _, r := range x.Entries {
			n, e := localUnits(r.Balance)
			if e != nil {
				return s, e
			}
			ut, e = localSum(ut, n)
			if e != nil {
				return s, e
			}
			s.Unbonding = append(s.Unbonding, stakeRow{Validator: x.Validator, Amount: r.Balance, Completion: r.Completion})
		}
	}
	s.UnbondingTotal = strconv.FormatUint(ut, 10)
	var r struct {
		Rows []struct {
			Validator string      `json:"validator_address"`
			Reward    []localCoin `json:"reward"`
		} `json:"rewards"`
		Total []localCoin `json:"total"`
	}
	if e := get("/cosmos/distribution/v1beta1/delegators/"+address+"/rewards", &r); e != nil {
		return s, e
	}
	if len(r.Rows) > 100 {
		return s, errors.New("Too many reward rows")
	}
	sum := new(big.Rat)
	for _, x := range r.Rows {
		if !validValidator(x.Validator) {
			return s, errors.New("Invalid reward validator")
		}
		n, e := localReward(x.Reward)
		if e != nil {
			return s, e
		}
		sum.Add(sum, n)
		s.Rewards = append(s.Rewards, stakeRow{Validator: x.Validator, Amount: n.FloatString(18)})
	}
	total, e := localReward(r.Total)
	if e != nil || sum.Cmp(total) != 0 {
		return s, errors.New("Reward total mismatch")
	}
	s.RewardsTotal = total.FloatString(18)
	var w struct {
		Address string `json:"withdraw_address"`
	}
	if e := get("/cosmos/distribution/v1beta1/delegators/"+address+"/withdraw_address", &w); e != nil {
		return s, e
	}
	if !validSendAddress(w.Address) {
		return s, errors.New("Invalid withdrawal address")
	}
	s.WithdrawAddress = w.Address
	var p struct {
		Params struct {
			Time  string `json:"unbonding_time"`
			Denom string `json:"bond_denom"`
		} `json:"params"`
	}
	if e := get("/cosmos/staking/v1beta1/params", &p); e != nil {
		return s, e
	}
	sec := strings.TrimSuffix(p.Params.Time, "s")
	n, e := canonicalNumber(sec)
	if e != nil || n == 0 || p.Params.Time != sec+"s" || p.Params.Denom != "uaur" {
		return s, errors.New("Unexpected staking parameters")
	}
	s.UnbondingSeconds = sec
	return s, nil
}

type localEvent struct {
	Type       string `json:"type"`
	Attributes []struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	} `json:"attributes"`
}

func (e localEvent) value(key string) (string, error) {
	var v string
	found := false
	for _, a := range e.Attributes {
		if a.Key == key {
			if found {
				return "", errors.New("Ambiguous event attribute")
			}
			found = true
			v = a.Value
		}
	}
	return v, nil
}

// Read integer uaur coin strings (not floating point). Unknown denominations
// fail closed instead of presenting a misleading total.
func localEventAmount(s string) (uint64, error) {
	if s == "" {
		return 0, nil
	}
	if !strings.HasSuffix(s, "uaur") {
		return 0, errors.New("Unsupported event denomination")
	}
	return localUnits(strings.TrimSuffix(s, "uaur"))
}

type localTx struct {
	Hash   string `json:"hash"`
	Height string `json:"height"`
	Index  uint32 `json:"index"`
	Raw    []byte `json:"tx"`
	Result struct {
		Code   *uint32      `json:"code"`
		Events []localEvent `json:"events"`
	} `json:"tx_result"`
}

func localHistoryRow(tx localTx, address string) (historyRow, error) {
	row := historyRow{Hash: tx.Hash, Height: tx.Height, Code: tx.Result.Code}
	if tx.Result.Code == nil || len(tx.Raw) == 0 || fmt.Sprintf("%X", sha256.Sum256(tx.Raw)) != tx.Hash {
		return row, errors.New("Invalid indexed transaction")
	}
	var received, debited, fee uint64
	for _, ev := range tx.Result.Events {
		var key string
		switch ev.Type {
		case "coin_spent":
			key = "spender"
		case "coin_received":
			key = "receiver"
		case "tx":
			key = "fee_payer"
		default:
			continue
		}
		who, e := ev.value(key)
		if e != nil {
			return row, e
		}
		if who != address {
			continue
		}
		amountKey := "amount"
		if ev.Type == "tx" {
			amountKey = "fee"
		}
		a, e := ev.value(amountKey)
		if e != nil {
			return row, e
		}
		n, e := localEventAmount(a)
		if e != nil {
			return row, e
		}
		switch ev.Type {
		case "coin_spent":
			debited, e = localSum(debited, n)
		case "coin_received":
			received, e = localSum(received, n)
		case "tx":
			fee, e = localSum(fee, n)
		}
		if e != nil {
			return row, e
		}
	}
	// Keep the actual liquid debit, including fees. The displayed fee is a
	// component of the debit, not an extra subtraction.
	if fee > debited {
		return row, errors.New("Fee exceeds indexed debit")
	}
	row.Received = strconv.FormatUint(received, 10)
	row.Sent = strconv.FormatUint(debited, 10)
	row.Fee = strconv.FormatUint(fee, 10)
	return row, nil
}

func historySnapshotFor(client *http.Client, address string, before uint64) (historySnapshot, error) {
	var h historySnapshot
	c, local := localPortfolioClient(client)
	if !local {
		err := getJSON(client, "/aurum/v1/history/"+address, &h)
		return h, err
	}
	if !validSendAddress(address) {
		return h, errors.New("Invalid wallet")
	}
	// Limit to a verified, fixed height so concurrent new blocks do not shift
	// the result window between search queries.
	height, e := getHeight(client)
	if e != nil {
		return h, e
	}
	n, e := canonicalNumber(height)
	if e != nil || n < before || n == 0 {
		return h, errors.New("Local history height is stale")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return localHistoryAt(ctx, c, address, height)
}
func localHistoryAt(ctx context.Context, c *http.Client, address, height string) (historySnapshot, error) {
	limited := false
	h := historySnapshot{snapshotHeader: snapshotHeader{Chain: chain, Address: address, Height: height}, Limited: &limited, Rows: []historyRow{}}
	top, e := canonicalNumber(height)
	if e != nil {
		return h, e
	}
	found := map[string]localTx{}
	for _, event := range []string{"message.sender", "transfer.sender", "transfer.recipient"} {
		q := url.Values{"query": {strconv.Quote(event + "='" + address + "' AND tx.height <= " + height)}, "page": {"1"}, "per_page": {"10"}, "order_by": {"\"desc\""}}
		var data struct {
			Error  json.RawMessage `json:"error"`
			Result *struct {
				Txs   []localTx `json:"txs"`
				Total string    `json:"total_count"`
			} `json:"result"`
		}
		if e := localReadJSON(ctx, c, localRPC, "/tx_search?"+q.Encode(), "", &data); e != nil {
			return h, e
		}
		if data.Result == nil || (len(data.Error) > 0 && string(data.Error) != "null") {
			return h, errors.New("Local transaction index unavailable")
		}
		count, e := canonicalNumber(data.Result.Total)
		if e != nil || len(data.Result.Txs) > 10 || count < uint64(len(data.Result.Txs)) || (count <= 10 && count != uint64(len(data.Result.Txs))) {
			return h, errors.New("Invalid history search count")
		}
		if count > uint64(len(data.Result.Txs)) {
			limited = true
		}
		for _, tx := range data.Result.Txs {
			bh, e := canonicalNumber(tx.Height)
			if e != nil || bh == 0 || bh > top || !hashPattern.MatchString(tx.Hash) || tx.Result.Code == nil || len(tx.Raw) == 0 || fmt.Sprintf("%X", sha256.Sum256(tx.Raw)) != tx.Hash {
				return h, errors.New("Invalid local history transaction")
			}
			if old, ok := found[tx.Hash]; ok {
				if old.Height != tx.Height || old.Index != tx.Index || *old.Result.Code != *tx.Result.Code {
					return h, errors.New("Conflicting indexed transaction")
				}
				continue
			}
			found[tx.Hash] = tx
		}
	}
	list := make([]localTx, 0, len(found))
	for _, tx := range found {
		list = append(list, tx)
	}
	sort.Slice(list, func(i, j int) bool {
		a, _ := canonicalNumber(list[i].Height)
		b, _ := canonicalNumber(list[j].Height)
		if a != b {
			return a > b
		}
		if list[i].Index != list[j].Index {
			return list[i].Index > list[j].Index
		}
		return list[i].Hash < list[j].Hash
	})
	if len(list) > 20 {
		list = list[:20]
		limited = true
	}
	for _, tx := range list {
		row, e := localHistoryRow(tx, address)
		if e != nil {
			return h, e
		}
		h.Rows = append(h.Rows, row)
	}
	return h, nil
}
