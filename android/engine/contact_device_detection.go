package engine

import (
	"errors"
	"time"
)

var errDeviceChangeDetected = errors.New("Verified device change detected; review and approve separately")

// Detection is informational only, after certificate signature verification.
// Never writes files, changes the accepted peer, or touches queues or streams.
func (a *App) noteVerifiedDeviceChange(c *Contact, old, next *Cert) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := a.validateRotationCandidateLocked(c, old, next); err != nil {
		return err
	}
	c.deviceChange = next
	c.deviceChangeOldDigest = old.Digest
	return errDeviceChangeDetected
}

// Caller holds c.mu. Approval, removal or expiry invalidates the indicator.
func (c *Contact) deviceChangePendingLocked() bool {
	return c.Entry.Status != "removed" && c.Cert != nil && c.deviceChange != nil &&
		c.Cert.Digest == c.deviceChangeOldDigest && c.Cert.PID != c.deviceChange.PID &&
		time.Now().Before(c.deviceChange.Expiry)
}
