package main

import (
	"math"
	"testing"
	"time"
)

func TestSyncRatio(t *testing.T) {
	p, n := syncRatio(7230, 11982)
	if math.Abs(p-7230.0/11982.0) > 1e-12 || n != 4752 {
		t.Fatal(p, n)
	}
	p, n = syncRatio(12, 10)
	if p != 1 || n != 0 {
		t.Fatal(p, n)
	}
	p, n = syncRatio(12, 0)
	if p != 0 || n != 0 {
		t.Fatal(p, n)
	}
}
func TestSyncStatusIdentity(t *testing.T) {
	now := time.Now()
	var s statusResponse
	s.Result.NodeInfo.Network = chain
	s.Result.NodeInfo.ID = localNodeID
	s.Result.ValidatorInfo.VotingPower = "0"
	s.Result.SyncInfo.Height = "10"
	s.Result.SyncInfo.BlockTime = now.Add(-time.Hour)
	h, age, e := syncStatus(s, localNodeID, now)
	if e != nil || h != 10 || age != time.Hour {
		t.Fatal(h, age, e)
	}
	s.Result.SyncInfo.BlockTime = now.Add(time.Minute)
	if _, _, e = syncStatus(s, localNodeID, now); e == nil {
		t.Fatal("future accepted")
	}
	s.Result.SyncInfo.BlockTime = now
	s.Result.NodeInfo.ID = "wrong"
	if _, _, e = syncStatus(s, localNodeID, now); e == nil {
		t.Fatal("wrong identity accepted")
	}
}
func TestHistoryTableFilter(t *testing.T) {
	r := historyTableRow{hash: "ABCDEF", credit: 10, debit: 0}
	if !historyTableMatches(r, "Incoming", "bcd") || historyTableMatches(r, "Outgoing", "") {
		t.Fatal("filter")
	}
	r.code = 1
	if historyTableMatches(r, "Incoming", "") || !historyTableMatches(r, "Failed", "") {
		t.Fatal("failed filter")
	}
}
