package main

import "testing"

func TestEconomicsSupply(t *testing.T) {
	n, e := economicsSupply([]localCoin{{Denom: "uaur", Amount: "100000000000000"}})
	if e != nil || n != 100000000000000 {
		t.Fatal(n, e)
	}
	for _, v := range [][]localCoin{nil, {{Denom: "uaur", Amount: "0"}}, {{Denom: "uaur", Amount: "100000000000001"}}, {{Denom: "uaur", Amount: "1"}, {Denom: "uaur", Amount: "2"}}} {
		if _, e = economicsSupply(v); e == nil {
			t.Fatal("invalid supply accepted")
		}
	}
}
func TestEconomicsMath(t *testing.T) {
	if economicsPercent(1, 4) != "25.0000%" {
		t.Fatal("share")
	}
	if economicsReduction(10, 12) != "−0.00000002 AUR" {
		t.Fatal("negative reduction")
	}
	if economicsPool(100, 60, 40) != nil || economicsPool(100, 60, 41) == nil {
		t.Fatal("pool invariant")
	}
	if v, e := economicsRate("0.1", true); e != nil || v != "10.00000000%" {
		t.Fatal(v, e)
	}
	if _, e := economicsRate("1.1", true); e == nil {
		t.Fatal("invalid tax")
	}
}
func TestEconomicsPower(t *testing.T) {
	a := economicsPower{"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", 50}
	b := economicsPower{"BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB", 150}
	if n, e := economicsValidatePower([]economicsPower{a, b}); e != nil || n != 200 {
		t.Fatal(n, e)
	}
	if _, e := economicsValidatePower([]economicsPower{a, a}); e == nil {
		t.Fatal("duplicate accepted")
	}
	b.Power = 0
	if _, e := economicsValidatePower([]economicsPower{a, b}); e == nil {
		t.Fatal("zero accepted")
	}
}
