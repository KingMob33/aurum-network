package main

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/libp2p/go-libp2p/core/peer"
)

const retiredPeerLimit = 32

func containsPeer(ids []string, id string) bool {
	for _, p := range ids {
		if p == id {
			return true
		}
	}
	return false
}

func validRetiredPeers(ids []string, current peer.ID) bool {
	if len(ids) > retiredPeerLimit {
		return false
	}
	seen := map[string]bool{current.String(): true}
	for _, id := range ids {
		p, err := peer.Decode(id)
		if err != nil || p.String() != id || len(id) != 52 || !strings.HasPrefix(id, "12D3KooW") || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

// Legacy files remain wallet-scoped. Only after rotation does the active store
// use wallet/peer; the first retired peer refers to the original wallet store.
func contactStorageID(e Entry, c *Cert) string {
	if len(e.RetiredPeers) == 0 {
		return c.Identity.Wallet
	}
	return c.Identity.Wallet + "/" + c.PID.String()
}
func (c *Contact) historyID() string { return contactStorageID(c.Entry, c.Cert) }

// Older clients must not open a rotated contact and send its legacy queue.
// Store the new certificate under a different field after the first rotation.
// Older clients cannot verify an absent "certificate". No legacy file is moved.
type entryWire struct {
	Alias              string          `json:"alias"`
	Certificate        json.RawMessage `json:"certificate,omitempty"`
	RotatedCertificate json.RawMessage `json:"rotated_certificate,omitempty"`
	Status             string          `json:"status,omitempty"`
	RetiredPeers       []string        `json:"retired_peers,omitempty"`
}

func (e Entry) MarshalJSON() ([]byte, error) {
	w := entryWire{Alias: e.Alias, Status: e.Status, RetiredPeers: e.RetiredPeers}
	if len(e.RetiredPeers) == 0 {
		w.Certificate = e.Certificate
	} else {
		w.RotatedCertificate = e.Certificate
	}
	return json.Marshal(w)
}
func (e *Entry) UnmarshalJSON(raw []byte) error {
	var w entryWire
	if err := json.Unmarshal(raw, &w); err != nil {
		return err
	}
	cert := w.Certificate
	if len(w.RetiredPeers) > 0 {
		if len(w.Certificate) != 0 || len(w.RotatedCertificate) == 0 {
			return errors.New("Invalid rotated contact format")
		}
		cert = w.RotatedCertificate
	} else if len(w.RotatedCertificate) != 0 {
		return errors.New("Unexpected rotated certificate")
	}
	*e = Entry{Alias: w.Alias, Certificate: cert, Status: w.Status, RetiredPeers: w.RetiredPeers}
	return nil
}

// Called only with explicitly approved old/new digests. Verify signed bytes
// through the existing Windows identity verifier; no wallet keyring access.
func (a *App) rotateContactCertificate(c *Contact, raw []byte, oldDigest, newDigest string) error {
	next, err := verified(raw, a.signer)
	if err != nil {
		return err
	}
	return a.applyVerifiedRotation(c, next, oldDigest, newDigest)
}

// Internal commit stage; next MUST have passed verified(). Tests use synthetic
// verified objects to exercise storage/locking independently of the signer.
func (a *App) applyVerifiedRotation(c *Contact, next *Cert, oldDigest, newDigest string) error {
	return a.commitVerifiedRotation(c, next, oldDigest, newDigest, false)
}

func (a *App) commitVerifiedRotation(c *Contact, next *Cert, oldDigest, newDigest string, automatic bool) error {
	if c == nil || next == nil || newDigest == "" || next.Digest != newDigest || oldDigest == "" {
		return errors.New("Rotation candidate changed; review again")
	}
	var reset func() error
	defer func() {
		if reset != nil {
			_ = reset()
		}
	}()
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
	if !walletPattern.MatchString(old.Identity.Wallet) || next.PID == "" || next.PID == old.PID || next.PID == a.own.PID || next.Identity.Wallet == a.own.Identity.Wallet || next.Identity.Peer != next.PID.String() {
		return errors.New("Invalid rotation identity")
	}
	// Reuse the normal renewal policy with only its same-peer restriction
	// satisfied in a temporary value. Network, wallet, time and expiry checks
	// are unchanged; the authenticated next object itself is never modified.
	comparable := *next
	comparable.PID = old.PID
	if err := checkContactRenewal(old, &comparable, time.Now()); err != nil {
		return err
	}
	if !validRetiredPeers(c.Entry.RetiredPeers, old.PID) || len(c.Entry.RetiredPeers) >= retiredPeerLimit || containsPeer(c.Entry.RetiredPeers, next.PID.String()) {
		return errors.New("Retired peer or archive limit")
	}
	retired := append(append([]string(nil), c.Entry.RetiredPeers...), old.PID.String())
	if !validRetiredPeers(retired, next.PID) {
		return errors.New("Invalid peer archive")
	}
	for _, other := range a.contacts {
		if other == c {
			continue
		}
		other.mu.Lock()
		conflict := (other.Cert != nil && other.Cert.PID == next.PID) || containsPeer(other.Entry.RetiredPeers, next.PID.String())
		other.mu.Unlock()
		if conflict {
			return errors.New("Peer already assigned to another contact")
		}
	}
	if c.history == nil || c.historyError || c.outbox == nil || c.inbox == nil || c.outbox.wallet != c.historyID() || c.inbox.wallet != c.historyID() {
		return errors.New("Encrypted storage unavailable or mismatched")
	}
	id := next.Identity.Wallet + "/" + next.PID.String()
	q := &Outbox{history: c.history, wallet: id}
	i := &Inbox{history: c.history, wallet: id}
	for _, p := range []string{c.history.path(id), q.path(), i.path()} {
		if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
			return errors.New("New peer storage already exists or is inaccessible")
		}
	}
	q, err := openOutbox(c.history, id)
	if err != nil {
		return err
	}
	i, err = openInbox(c.history, id)
	if err != nil {
		return err
	}
	if len(q.records) != 0 || len(i.state.Seen) != 0 || len(i.state.Recent) != 0 {
		return errors.New("New peer storage is not empty")
	}
	e := c.Entry
	e.RetiredPeers = retired
	e.Certificate = append([]byte(nil), next.Raw...)
	if err = persistContactRenewal(a.dir, c, e); err != nil {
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
	// Existing dial/flush workers own their flags. Old streams cannot attach
	// or receive after the certificate changes.
	if s != nil {
		reset = s.Reset
	}
	return nil
}
