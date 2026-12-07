package main

import (
	"testing"
	"time"
)

func TestIdentityExpiryStatus(t *testing.T) {
	now := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	cases := []struct {
		name      string
		remaining time.Duration
		want      string
	}{
		{"expired", -time.Second, "expired"},
		{"exact expiry", 0, "expired"},
		{"one second left", time.Second, "urgent"},
		{"exactly 24h", 24 * time.Hour, "urgent"},
		{"24h plus 1s", 24*time.Hour + time.Second, "recommended"},
		{"exactly 7d", 7 * 24 * time.Hour, "recommended"},
		{"7d plus 1s", 7*24*time.Hour + time.Second, "valid"},
		{"30d", 30 * 24 * time.Hour, "valid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := identityExpiryStatus(now.Add(tc.remaining), now); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
