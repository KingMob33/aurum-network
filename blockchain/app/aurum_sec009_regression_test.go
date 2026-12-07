package app

import (
	"bytes"
	"testing"

	sdkmath "cosmossdk.io/math"
	"github.com/cosmos/cosmos-sdk/codec/address"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/crypto/keys/ed25519"
	sdk "github.com/cosmos/cosmos-sdk/types"
	stakingtypes "github.com/cosmos/cosmos-sdk/x/staking/types"
)

func TestAurumSEC009Regression(t *testing.T) {
	ac := address.NewBech32Codec("aurvaloper")

	addr, err := ac.BytesToString(bytes.Repeat([]byte{0x42}, 20))
	if err != nil {
		t.Fatal(err)
	}

	pub, err := codectypes.NewAnyWithValue(
		&ed25519.PubKey{
			Key: bytes.Repeat([]byte{0x24}, 32),
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name   string
		stake  int64
		min    int64
		accept bool
	}{
		{"zero", 0, 1, false},
		{"one_uaur", 1, 1, false},
		{"one_aur", 100000000, 1, false},
		{"below_5000", 499999999999, 1, false},
		{"5000_low_minimum", 500000000000, 1, false},
		{"below_declared_minimum", 499999999999, 500000000000, false},
		{"5000_correct_minimum", 500000000000, 500000000000, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg := stakingtypes.MsgCreateValidator{
				ValidatorAddress: addr,
				Pubkey:           pub,
				Value: sdk.NewCoin(
					"uaur",
					sdkmath.NewInt(tc.stake),
				),
				MinSelfDelegation: sdkmath.NewInt(tc.min),
				Description: stakingtypes.Description{
					Moniker: "audit-validator",
				},
				Commission: stakingtypes.CommissionRates{
					Rate:          sdkmath.LegacyNewDecWithPrec(1, 1),
					MaxRate:       sdkmath.LegacyNewDecWithPrec(2, 1),
					MaxChangeRate: sdkmath.LegacyNewDecWithPrec(1, 2),
				},
			}

			err := msg.Validate(ac)
			accepted := err == nil

			t.Logf(
				"STAKE=%d MIN=%d ACCEPTED=%v ERROR=%v",
				tc.stake, tc.min, accepted, err,
			)

			if accepted != tc.accept {
				t.Fatalf(
					"unexpected result: accepted=%v expected=%v",
					accepted, tc.accept,
				)
			}
		})
	}
}
