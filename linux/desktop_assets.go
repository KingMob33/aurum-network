package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

type desktopAssets struct {
	Height                                      string
	Liquid, Delegated, Unbonding, Reward, Total uint64
}

func assembleDesktopAssets(liquid, delegated, unbonding, reward string) (desktopAssets, error) {
	var a desktopAssets
	var err error
	if a.Liquid, err = localUnits(liquid); err != nil {
		return desktopAssets{}, err
	}
	if a.Delegated, err = localUnits(delegated); err != nil {
		return desktopAssets{}, err
	}
	if a.Unbonding, err = localUnits(unbonding); err != nil {
		return desktopAssets{}, err
	}
	if a.Reward, err = rewardWhole(reward); err != nil {
		return desktopAssets{}, err
	}
	if a.Total, err = localSum(a.Liquid, a.Delegated); err != nil {
		return desktopAssets{}, err
	}
	if a.Total, err = localSum(a.Total, a.Unbonding); err != nil {
		return desktopAssets{}, err
	}
	return a, nil
}

// Same-height REST reads, only through the local backend. The public API
// cannot currently prove a common height for liquid and staking balances.
func readDesktopAssets(client *http.Client, address string) (desktopAssets, error) {
	c, ok := localPortfolioClient(client)
	if !ok || !validSendAddress(address) {
		return desktopAssets{}, errors.New("Local verified portfolio required")
	}
	var last error
	for attempt := 0; attempt < 2; attempt++ {
		h, err := getHeight(client)
		if err != nil {
			return desktopAssets{}, err
		}
		before, err := canonicalNumber(h)
		if err != nil {
			return desktopAssets{}, err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		s, err := localStakingAt(ctx, c, address, h)
		var response struct {
			Balance localCoin `json:"balance"`
		}
		if err == nil {
			_, err = validatorSummaries(s, address, before)
		}
		if err == nil {
			err = localReadJSON(ctx, c, localREST, "/cosmos/bank/v1beta1/balances/"+address+"/by_denom?denom=uaur", h, &response)
		}
		cancel()
		if err != nil {
			last = err
			continue
		}
		if response.Balance.Denom != "uaur" {
			return desktopAssets{}, errors.New("Unexpected balance denomination")
		}
		a, err := assembleDesktopAssets(response.Balance.Amount, s.Delegated, s.UnbondingTotal, s.RewardsTotal)
		if err != nil {
			return desktopAssets{}, err
		}
		if _, err = getHeight(client); err != nil {
			return desktopAssets{}, err
		}
		a.Height = h
		return a, nil
	}
	return desktopAssets{}, fmt.Errorf("Common-height portfolio unavailable: %w", last)
}
