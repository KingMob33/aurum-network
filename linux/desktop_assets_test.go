package main

import "testing"

func TestDesktopAssets(t *testing.T) {
	a, err := assembleDesktopAssets("4900030", "8000000", "2000000", "2910.99")
	if err != nil || a.Total != 14900030 || a.Reward != 2910 {
		t.Fatal(a, err)
	}
	for _, v := range [][4]string{{"-1", "0", "0", "0"}, {"100000000000000", "1", "0", "0"}, {"1", "0", "0", "NaN"}} {
		if _, err = assembleDesktopAssets(v[0], v[1], v[2], v[3]); err == nil {
			t.Fatal("Invalid portfolio accepted")
		}
	}
}
