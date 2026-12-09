package main

import (
	"errors"
	"math/big"
	"sort"
	"strings"
)

type validatorSummary struct {
	Address, Name, Status, NetworkStake, Commission string
	Delegated, Reward, Unbonding                    uint64
	Known                                           bool
}

func rewardWhole(value string) (uint64, error) {
	r, err := chainDecimal(value)
	if err != nil {
		return 0, err
	}
	n := new(big.Int).Quo(r.Num(), r.Denom())
	if !n.IsUint64() || n.Uint64() > maxUnits {
		return 0, errors.New("Invalid reward amount")
	}
	return n.Uint64(), nil
}

func validatorSummaries(s stakingSnapshot, address string, before uint64) ([]validatorSummary, error) {
	// Reuse the existing total, denomination, status and snapshot validation.
	if _, _, err := formatStakingSnapshot(s, address, before); err != nil {
		return nil, err
	}
	byAddress := map[string]*validatorSummary{}
	for _, v := range s.Validators {
		if !validValidator(v.Address) {
			return nil, errors.New("Invalid validator checksum")
		}
		name := v.Moniker
		if name == "" {
			name = v.Address
		}
		status := strings.TrimPrefix(v.Status, "BOND_STATUS_")
		if *v.Jailed {
			status = "JAILED"
		}
		rate, err := chainDecimal(v.Commission)
		if err != nil {
			return nil, err
		}
		rate.Mul(rate, big.NewRat(100, 1))
		stake, err := displayUnits(v.Tokens)
		if err != nil {
			return nil, err
		}
		byAddress[v.Address] = &validatorSummary{Address: v.Address, Name: name, Status: status, NetworkStake: strings.TrimSuffix(stake, " AUR"), Commission: rate.FloatString(2) + "%", Known: true}
	}
	for _, d := range s.Delegations {
		row := byAddress[d.Validator]
		if row == nil {
			return nil, errors.New("Unknown delegated validator")
		}
		n, err := canonicalNumber(d.Amount)
		if err != nil || n > maxUnits {
			return nil, errors.New("Invalid delegation")
		}
		row.Delegated = n
	}
	for _, r := range s.Rewards {
		row := byAddress[r.Validator]
		if row == nil {
			return nil, errors.New("Unknown reward validator")
		}
		n, err := rewardWhole(r.Amount)
		if err != nil {
			return nil, err
		}
		row.Reward = n
	}
	for _, u := range s.Unbonding {
		if !validValidator(u.Validator) {
			return nil, errors.New("Invalid unbonding validator")
		}
		row := byAddress[u.Validator]
		if row == nil {
			row = &validatorSummary{Address: u.Validator, Name: u.Validator, Status: "UNKNOWN", NetworkStake: "—", Commission: "—"}
			byAddress[u.Validator] = row
		}
		n, err := canonicalNumber(u.Amount)
		if err != nil || n > maxUnits || row.Unbonding > maxUnits-n {
			return nil, errors.New("Invalid unbonding sum")
		}
		row.Unbonding += n
	}
	rows := make([]validatorSummary, 0, len(byAddress))
	for _, r := range byAddress {
		rows = append(rows, *r)
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		ai, bi := a.Delegated > 0 || a.Unbonding > 0, b.Delegated > 0 || b.Unbonding > 0
		// Sort personal positions first, then deterministically by moniker/address.
		if ai != bi {
			return ai
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Address < b.Address
	})
	return rows, nil
}

func claimEstimate(reward uint64) string {
	if reward >= sendFee {
		return formatAUR(reward - sendFee)
	}
	return "-" + formatAUR(sendFee-reward)
}
