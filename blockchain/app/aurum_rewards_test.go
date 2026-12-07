package app

import (
	"testing"
)

func TestAurumHalving(t *testing.T) {

	cases := []struct {
		height int64
		want   int64
	}{
		{0, 0},
		{1, 0},
		{2, 206679895},
		{21761, 206679895},
		{21762, 206679894},
		{120961, 206679894},
		{120962, 103339948},
		{131841, 103339948},
		{131842, 103339947},
		{241921, 103339947},
		{241922, 51669974},
		{307841, 51669974},
		{307842, 51669973},
		{362881, 51669973},
		{7741442, 0},
	}

	for _, c := range cases {
		got := aurumBlockReward(c.height)

		if got != c.want {
			t.Fatalf(
				"height=%d reward=%d want=%d",
				c.height, got, c.want,
			)
		}
	}
}

func TestAurumRewardBudget(t *testing.T) {

	var total int64

	for epoch := int64(0); epoch < 64; epoch++ {

		var paid int64

		for i := int64(0); i < AurumHalvingBlocks; i++ {
			height := 2 + epoch*AurumHalvingBlocks + i
			reward := aurumBlockReward(height)

			if reward < 0 {
				t.Fatal("Negative reward")
			}

			paid += reward
		}

		expected := AurumRewardFund >> uint(epoch+1)

		if paid != expected {
			t.Fatalf(
				"epoch=%d paid=%d expected=%d",
				epoch, paid, expected,
			)
		}

		total += paid
	}

	if total > AurumRewardFund {
		t.Fatal("Reward fund exceeded")
	}

	t.Logf("Fund: %d", AurumRewardFund)
	t.Logf("Total scheduled: %d", total)
	t.Logf("Remaining dust: %d", AurumRewardFund-total)
}
