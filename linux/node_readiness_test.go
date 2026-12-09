package main

import (
	"testing"
	"time"
)

func TestDashboardInterval(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  time.Duration
	}{
		{"0", 0}, {"30", 30 * time.Second}, {"60", time.Minute}, {"invalid", 0},
	} {
		if dashboardInterval(tc.input) != tc.want {
			t.Fatal("invalid interval", tc.input)
		}
	}
}

func TestLocalRPCReadiness(t *testing.T) {
	var s statusResponse
	s.Result.NodeInfo.ID = localNodeID
	s.Result.NodeInfo.Network = chain
	s.Result.ValidatorInfo.VotingPower = "0"
	s.Result.SyncInfo.Height = "6107"
	now := time.Now()
	s.Result.SyncInfo.BlockTime = now
	if got, err := describeLocalRPC(s, now); err != nil || got != "RPC ready - synchronized" {
		t.Fatal(got, err)
	}
	s.Result.SyncInfo.CatchingUp = true
	if got, err := describeLocalRPC(s, now); err != nil || got != "RPC ready - synchronizing" {
		t.Fatal(got, err)
	}
	s.Result.SyncInfo.CatchingUp = false
	s.Result.SyncInfo.BlockTime = now.Add(-time.Minute * 2)
	if got, err := describeLocalRPC(s, now); err != nil || got != "RPC ready - stale or invalid block time" {
		t.Fatal(got, err)
	}
	s.Result.NodeInfo.ID = "wrong"
	if _, err := describeLocalRPC(s, now); err == nil {
		t.Fatal("wrong identity accepted")
	}
	s.Result.NodeInfo.ID = localNodeID
	s.Result.ValidatorInfo.VotingPower = "1"
	if _, err := describeLocalRPC(s, now); err == nil {
		t.Fatal("validator accepted")
	}
}
