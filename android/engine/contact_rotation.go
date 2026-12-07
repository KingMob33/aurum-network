package engine

import (
	"errors"
	"os"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
)

const retiredPeerLimit = 32

func validRetiredPeers(ids []string, current peer.ID) bool {
	if len(ids) > retiredPeerLimit {
		return false
	}
	seen := map[string]bool{current.String(): true}
	for _, id := range ids {
		p, err := peer.Decode(id)
		if err != nil || p.String() != id || !peerPattern.MatchString(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

// Only call after explicit local approval of BOTH certificate digests. The HTTP
// confirmation endpoint is deliberately not installed until its UI is ready.
// Reverify the signed bytes; never trust the directory or a caller's parsed fields.
func (a *App) rotateContactCertificate(c *Contact, raw []byte, oldDigest, newDigest string) error {
	return a.commitRotationCertificate(c, raw, oldDigest, newDigest, false)
}

func (a *App) commitRotationCertificate(c *Contact, raw []byte, oldDigest, newDigest string, automatic bool) error {
	next, err := verified(raw)
	if err != nil {
		return err
	}
	if newDigest == "" || next.Digest != newDigest {
		return errors.New("Rotation candidate changed; review again")
	}
	var reset func() error
	defer func() {
		if reset != nil {
			_ = reset()
		}
	}()
	if !c.refreshMu.TryLock() {
		return errors.New("Contact refresh in progress; retry")
	}
	defer c.refreshMu.Unlock()
	a.mu.Lock()
	defer a.mu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	old := c.Cert
	if old == nil || a.own == nil || a.contacts[old.Identity.Wallet] != c || old.Digest != oldDigest {
		return errors.New("Current contact changed; review again")
	}
	if automatic && (c.Entry.Status != "" || !time.Now().Before(a.own.Expiry)) {
		return errors.New("Automatic rotation requires active contact and valid local identity")
	}
	if c.Entry.Status == "removed" {
		return errors.New("Restore contact first")
	}
	if next.Identity.Wallet != old.Identity.Wallet || next.Identity.Network != old.Identity.Network || next.Identity.Genesis != old.Identity.Genesis || next.PID == old.PID || next.PID == a.own.PID || next.Identity.Wallet == a.own.Identity.Wallet {
		return errors.New("Invalid rotation identity")
	}
	if next.Identity.Issued <= old.Identity.Issued || !time.Now().Before(next.Expiry) {
		return errors.New("Rotation rollback or expired certificate")
	}
	if !validRetiredPeers(c.Entry.RetiredPeers, old.PID) || len(c.Entry.RetiredPeers) >= retiredPeerLimit {
		return errors.New("Retired peer archive limit or invalid metadata")
	}
	for _, id := range c.Entry.RetiredPeers {
		if id == next.PID.String() {
			return errors.New("Previously retired peer cannot be reactivated")
		}
	}
	for _, other := range a.contacts {
		if other == c {
			continue
		}
		other.mu.Lock()
		conflict := other.Cert != nil && other.Cert.PID == next.PID
		for _, id := range other.Entry.RetiredPeers {
			if id == next.PID.String() {
				conflict = true
			}
		}
		other.mu.Unlock()
		if conflict {
			return errors.New("Peer already assigned to another contact")
		}
	}
	if c.history == nil || c.historyBlocked || c.outbox == nil || c.inbox == nil {
		return errors.New("Encrypted storage unavailable; rotation blocked")
	}
	if c.outbox.wallet != c.historyID() || c.inbox.wallet != c.historyID() {
		return errors.New("Current storage identity mismatch")
	}
	id := next.Identity.Wallet + "/" + next.PID.String()
	h := receiptStorage(c.history)
	// Refuse orphan or previously used storage instead of reactivating its queue.
	q := &Outbox{history: h, wallet: id}
	i := &Inbox{history: h, wallet: id}
	for _, path := range []string{c.history.path(id), q.path(), i.path()} {
		if _, e := os.Lstat(path); !errors.Is(e, os.ErrNotExist) {
			return errors.New("New peer storage already exists or is inaccessible")
		}
	}
	q, err = openOutbox(h, id)
	if err != nil {
		return err
	}
	i, err = openInbox(h, id)
	if err != nil {
		return err
	}
	// No old queue records or receipt tombstones are copied into the new peer.
	if len(q.records) != 0 || len(i.state.Seen) != 0 || len(i.state.Recent) != 0 {
		return errors.New("New peer storage is not empty")
	}
	e := c.Entry
	e.RetiredPeers = append(append([]string(nil), e.RetiredPeers...), old.PID.String())
	e.Certificate = append([]byte(nil), next.Raw...)
	// One contact-file replacement is the commit point. All old encrypted files
	// remain untouched. A restart opens only the new peer's storage.
	if err = persistManagedContact(a.dir, old.Identity.Wallet, e); err != nil {
		return err
	}
	s := c.stream
	c.stream = nil
	c.Entry = e
	c.Cert = next
	c.autoDeviceChangedPeer = ""
	if automatic {
		c.autoDeviceChangedPeer = next.PID.String()
	}
	c.messages = nil
	c.outbox = q
	c.inbox = i
	c.reliable = false
	c.outboxError = false
	c.retryAt = time.Time{}
	// Do not reset dialing/flushing flags: existing workers own those flags.
	if s != nil {
		reset = s.Reset
	}
	return nil
}
