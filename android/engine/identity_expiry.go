package engine

import "time"

// Classify a verified certificate using the backend clock.
func identityExpiryStatus(expiry, now time.Time) string {
	remaining := expiry.Sub(now)
	switch {
	case remaining <= 0:
		return "expired"
	case remaining <= 24*time.Hour:
		return "urgent"
	case remaining <= 7*24*time.Hour:
		return "recommended"
	default:
		return "valid"
	}
}
