package main

import "testing"

func testValidatorSummarySnapshot() stakingSnapshot {
	a := "aur1ppppppppppppppppppppppppppppppppr0wzqm"
	v1 := "aurvaloper1pppppppppppppppppppppppppppppppp6ca3ut"
	v2 := "aurvaloper1zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzfrvcs9"
	v3 := "aurvaloper1rrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrl2rl5c"
	jailed := false
	return stakingSnapshot{snapshotHeader: snapshotHeader{Chain: chain, Address: a, Height: "100"}, Delegated: "8000000", RewardsTotal: "439551.999999999999999999", UnbondingTotal: "2000000", UnbondingSeconds: "1814400", WithdrawAddress: a,
		Validators:  []validatorRow{{Address: v1, Moniker: "V001", Status: "BOND_STATUS_BONDED", Jailed: &jailed, Tokens: "500000000000", Commission: "0.1"}, {Address: v2, Moniker: "V004", Status: "BOND_STATUS_BONDED", Jailed: &jailed, Tokens: "503536000000", Commission: "0.1"}},
		Delegations: []stakeRow{{Validator: v2, Amount: "8000000"}}, Rewards: []stakeRow{{Validator: v2, Amount: "439551.999999999999999999"}}, Unbonding: []stakeRow{{Validator: v2, Amount: "500000", Completion: "2026-12-28T20:39:01Z"}, {Validator: v2, Amount: "1000000", Completion: "2026-12-29T20:39:01Z"}, {Validator: v3, Amount: "500000", Completion: "2026-12-30T20:39:01Z"}}}
}
func TestValidatorSummaryAggregation(t *testing.T) {
	s := testValidatorSummarySnapshot()
	rows, err := validatorSummaries(s, s.Address, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[0].Name != "V004" || rows[0].Delegated != 8000000 || rows[0].Reward != 439551 || rows[0].Unbonding != 1500000 || rows[0].Commission != "10.00%" || rows[0].NetworkStake != "5035.36000000" {
		t.Fatalf("Unexpected rows: %+v", rows)
	}
	if rows[1].Known || rows[1].Unbonding != 500000 || rows[2].Delegated != 0 || rows[2].Reward != 0 {
		t.Fatalf("Unexpected positions: %+v", rows)
	}
}
func TestValidatorSummaryRejectsInconsistent(t *testing.T) {
	s := testValidatorSummarySnapshot()
	s.RewardsTotal = "1"
	if _, err := validatorSummaries(s, s.Address, 100); err == nil {
		t.Fatal("Invalid total accepted")
	}
	s = testValidatorSummarySnapshot()
	s.Delegations = append(s.Delegations, s.Delegations[0])
	s.Delegated = "16000000"
	if _, err := validatorSummaries(s, s.Address, 100); err == nil {
		t.Fatal("Duplicate delegation accepted")
	}
}
func TestValidatorClaimEstimate(t *testing.T) {
	if claimEstimate(sendFee+1) != formatAUR(1) || claimEstimate(sendFee-1) != "-"+formatAUR(1) || claimEstimate(sendFee) != formatAUR(0) {
		t.Fatal("Incorrect estimated net")
	}
}
