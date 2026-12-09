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
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const economicsGenesisSHA = "cfc0e1d7630db99a12ea6b6504e541aa0eaf6b51a1213d15685e42e77ca2af45"

type economicsPower struct {
	Address string
	Power   uint64
}
type economicsSnapshot struct {
	Height                             string
	Genesis, Supply, Bonded, NotBonded uint64
	Community, Inflation, Tax          string
	Powers                             []economicsPower
	TotalPower                         uint64
	Warnings                           []string
}

func economicsSupply(coins []localCoin) (uint64, error) {
	seen := false
	var n uint64
	for _, c := range coins {
		if c.Denom != "uaur" {
			continue
		}
		if seen {
			return 0, errors.New("Duplicate uaur supply")
		}
		var err error
		n, err = localUnits(c.Amount)
		if err != nil {
			return 0, err
		}
		seen = true
	}
	if !seen || n == 0 {
		return 0, errors.New("Missing or zero uaur supply")
	}
	return n, nil
}

func economicsGenesis() (uint64, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return 0, err
	}
	path := filepath.Join(home, ".aurum-linux-testnet-2", "config", "genesis.json")
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return 0, errors.New("Invalid genesis file")
	}
	const limit = 16 << 20
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return 0, err
	}
	if len(b) > limit || fmt.Sprintf("%x", sha256.Sum256(b)) != economicsGenesisSHA {
		return 0, errors.New("Genesis SHA256 mismatch")
	}
	var g struct {
		Chain string `json:"chain_id"`
		App   struct {
			Bank struct {
				Supply []localCoin `json:"supply"`
			} `json:"bank"`
		} `json:"app_state"`
	}
	if err = json.Unmarshal(b, &g); err != nil {
		return 0, err
	}
	if g.Chain != chain {
		return 0, errors.New("Unexpected genesis chain")
	}
	return economicsSupply(g.App.Bank.Supply)
}

func economicsReduction(genesis, supply uint64) string {
	if supply > genesis {
		return "−" + formatAUR(supply-genesis)
	}
	return formatAUR(genesis - supply)
}
func economicsPercent(n, d uint64) string {
	if d == 0 {
		return "Unavailable"
	}
	r := new(big.Rat).SetFrac(new(big.Int).SetUint64(n), new(big.Int).SetUint64(d))
	return r.Mul(r, big.NewRat(100, 1)).FloatString(4) + "%"
}
func economicsRate(raw string, capped bool) (string, error) {
	r, err := chainDecimal(raw)
	if err != nil {
		return "", err
	}
	if capped && r.Cmp(big.NewRat(1, 1)) > 0 {
		return "", errors.New("Invalid rate")
	}
	return r.Mul(r, big.NewRat(100, 1)).FloatString(8) + "%", nil
}
func economicsPool(supply, bonded, notBonded uint64) error {
	if supply == 0 || bonded > supply || notBonded > supply-bonded {
		return errors.New("Inconsistent supply and staking pool")
	}
	return nil
}

var economicsAddressPattern = regexp.MustCompile(`^[0-9A-Fa-f]{40}$`)

func economicsValidatePower(rows []economicsPower) (uint64, error) {
	if len(rows) == 0 || len(rows) > 100 {
		return 0, errors.New("Incomplete consensus set")
	}
	seen := map[string]bool{}
	var sum uint64
	for _, v := range rows {
		id := strings.ToUpper(v.Address)
		if !economicsAddressPattern.MatchString(id) || seen[id] || v.Power == 0 || v.Power > ^uint64(0)-sum {
			return 0, errors.New("Invalid consensus validator")
		}
		seen[id] = true
		sum += v.Power
	}
	return sum, nil
}

func readEconomics(client *http.Client) (economicsSnapshot, error) {
	var s economicsSnapshot
	c, ok := localPortfolioClient(client)
	if !ok {
		return s, errors.New("Tokenomics requires Full Node Mode. No remote fallback.")
	}
	initial, err := economicsGenesis()
	if err != nil {
		return s, err
	}
	h, err := getHeight(client)
	if err != nil {
		return s, err
	}
	s.Height = h
	s.Genesis = initial
	ctx, cancel := context.WithTimeout(context.Background(), 24*time.Second)
	defer cancel()
	read := func(path string, out any) error { return localReadJSON(ctx, c, localREST, path, h, out) }
	var supply struct {
		Amount localCoin `json:"amount"`
	}
	if err = read("/cosmos/bank/v1beta1/supply/by_denom?denom=uaur", &supply); err != nil {
		return s, err
	}
	if s.Supply, err = economicsSupply([]localCoin{supply.Amount}); err != nil {
		return s, err
	}
	var pool struct {
		Pool struct {
			Bonded    string `json:"bonded_tokens"`
			NotBonded string `json:"not_bonded_tokens"`
		} `json:"pool"`
	}
	if err = read("/cosmos/staking/v1beta1/pool", &pool); err != nil {
		return s, err
	}
	if s.Bonded, err = localUnits(pool.Pool.Bonded); err != nil {
		return s, err
	}
	if s.NotBonded, err = localUnits(pool.Pool.NotBonded); err != nil {
		return s, err
	}
	if err = economicsPool(s.Supply, s.Bonded, s.NotBonded); err != nil {
		return s, err
	}
	// Optional metrics fail independently; never replace missing data with zero.
	s.Community = "Unavailable"
	s.Inflation = "Unavailable"
	s.Tax = "Unavailable"
	var community struct {
		Pool []localCoin `json:"pool"`
	}
	if e := read("/cosmos/distribution/v1beta1/community_pool", &community); e == nil && community.Pool != nil {
		// The chain currently uses uaur only. Reject unexpected or duplicate denominations.
		r, e := localReward(community.Pool)
		if e == nil && r.Cmp(new(big.Rat).SetInt(new(big.Int).SetUint64(s.Supply))) <= 0 {
			n := new(big.Int).Quo(r.Num(), r.Denom())
			s.Community = formatAUR(n.Uint64())
		}
	}
	if s.Community == "Unavailable" {
		s.Warnings = append(s.Warnings, "Community pool not verified")
	}
	var inflation struct {
		Inflation string `json:"inflation"`
	}
	if e := read("/cosmos/mint/v1beta1/inflation", &inflation); e == nil {
		if v, e := economicsRate(inflation.Inflation, false); e == nil {
			s.Inflation = v
		}
	}
	if s.Inflation == "Unavailable" {
		s.Warnings = append(s.Warnings, "Mint inflation not verified")
	}
	var distribution struct {
		Params struct {
			Tax string `json:"community_tax"`
		} `json:"params"`
	}
	if e := read("/cosmos/distribution/v1beta1/params", &distribution); e == nil {
		if v, e := economicsRate(distribution.Params.Tax, true); e == nil {
			s.Tax = v
		}
	}
	if s.Tax == "Unavailable" {
		s.Warnings = append(s.Warnings, "Community tax not verified")
	}
	var consensus struct {
		Result struct {
			Height     string `json:"block_height"`
			Total      string `json:"total"`
			Count      string `json:"count"`
			Validators []struct {
				Address string `json:"address"`
				Power   string `json:"voting_power"`
			} `json:"validators"`
		} `json:"result"`
	}
	if err = localReadJSON(ctx, c, localRPC, "/validators?height="+h+"&per_page=100&page=1", "", &consensus); err != nil {
		return s, err
	}
	r := consensus.Result
	count, err := canonicalNumber(r.Total)
	if err != nil || count != uint64(len(r.Validators)) || r.Height != h {
		return s, errors.New("Incomplete or wrong-height consensus set")
	}
	pageCount, err := canonicalNumber(r.Count)
	if err != nil || pageCount != count {
		return s, errors.New("Consensus page count mismatch")
	}
	for _, v := range r.Validators {
		n, e := canonicalNumber(v.Power)
		if e != nil {
			return s, e
		}
		s.Powers = append(s.Powers, economicsPower{strings.ToUpper(v.Address), n})
	}
	if s.TotalPower, err = economicsValidatePower(s.Powers); err != nil {
		return s, err
	}
	sort.Slice(s.Powers, func(i, j int) bool {
		if s.Powers[i].Power == s.Powers[j].Power {
			return s.Powers[i].Address < s.Powers[j].Address
		}
		return s.Powers[i].Power > s.Powers[j].Power
	})
	after, err := getHeight(client)
	if err != nil {
		return s, err
	}
	a, e := canonicalNumber(after)
	b, e2 := canonicalNumber(h)
	if e != nil || e2 != nil || a < b {
		return s, errors.New("Node height moved backwards")
	}
	return s, nil
}
