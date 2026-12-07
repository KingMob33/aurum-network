package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// The preview is informational only. Confirmation fetches the signed certificate
// again and the rotation engine checks both reviewed digests under its locks.
type rotationReview struct {
	Wallet    string `json:"wallet"`
	OldPeer   string `json:"old_peer"`
	NewPeer   string `json:"new_peer"`
	OldDigest string `json:"old_digest"`
	NewDigest string `json:"new_digest"`
	Issued    int64  `json:"issued_at"`
	Expires   int64  `json:"expires_at"`
}

func (a *App) rotationCandidate(c *Contact) (*Cert, *Cert, error) {
	if a.directory == nil {
		return nil, nil, errors.New("Directory not configured")
	}
	c.mu.Lock()
	old := c.Cert
	removed := c.Entry.Status == "removed"
	c.mu.Unlock()
	if old == nil || removed {
		return nil, nil, errors.New("Restore contact first")
	}
	raw, err := a.directory.request(http.MethodGet, old.Identity.Wallet, nil)
	if err != nil {
		return nil, nil, err
	}
	next, err := verified(raw, a.signer)
	if err != nil {
		return nil, nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := a.validateRotationCandidateLocked(c, old, next); err != nil {
		return nil, nil, err
	}
	return old, next, nil
}

// Caller holds c.mu. Both certificates were already verified by the caller.
// Preview/detection are not authorization; the commit checks storage and conflicts again.
func (a *App) validateRotationCandidateLocked(c *Contact, old, next *Cert) error {
	if old == nil || next == nil || next.PID == "" || next.Identity.Peer != next.PID.String() || a.own == nil || next.Identity.Wallet == a.own.Identity.Wallet || !time.Now().Before(next.Expiry) {
		return errors.New("Invalid rotation identity")
	}
	if next.Identity.Wallet != old.Identity.Wallet || next.Identity.Network != old.Identity.Network || next.Identity.Genesis != old.Identity.Genesis || a.own == nil || next.PID == a.own.PID {
		return errors.New("Invalid rotation identity")
	}
	if next.PID == old.PID {
		return errors.New("Same peer: use Refresh certificate instead")
	}
	comparable := *next
	comparable.PID = old.PID
	if err := checkContactRenewal(old, &comparable, time.Now()); err != nil {
		return err
	}
	if c.Cert != old || c.Entry.Status == "removed" {
		return errors.New("Contact changed; review again")
	}
	if !validRetiredPeers(c.Entry.RetiredPeers, old.PID) || len(c.Entry.RetiredPeers) >= retiredPeerLimit {
		return errors.New("Retired peer archive limit or invalid metadata")
	}
	for _, id := range c.Entry.RetiredPeers {
		if id == next.PID.String() {
			return errors.New("Previously retired peer cannot be reactivated")
		}
	}
	return nil
}

func (a *App) rotationRoutes(mux *http.ServeMux, authorized func(http.ResponseWriter, *http.Request, string) bool) {
	route := func(confirm bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !authorized(w, r, "POST") {
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 2048)
			var b struct {
				Wallet    string `json:"wallet"`
				OldDigest string `json:"old_digest"`
				NewDigest string `json:"new_digest"`
			}
			if json.NewDecoder(r.Body).Decode(&b) != nil || !walletPattern.MatchString(b.Wallet) || (confirm && (len(b.OldDigest) != 64 || len(b.NewDigest) != 64)) {
				http.Error(w, "Invalid rotation request", 400)
				return
			}
			c := a.get(b.Wallet)
			if c == nil {
				http.Error(w, "Unknown wallet", 404)
				return
			}
			old, next, err := a.rotationCandidate(c)
			if err != nil {
				http.Error(w, err.Error(), 409)
				return
			}
			if confirm {
				if old.Digest != b.OldDigest || next.Digest != b.NewDigest {
					http.Error(w, "Certificate changed; review again", 409)
					return
				}
				if err = a.applyVerifiedRotation(c, next, b.OldDigest, b.NewDigest); err != nil {
					http.Error(w, err.Error(), 409)
					return
				}
				w.WriteHeader(204)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			issued, err := certificateIssuedAt(next)
			if err != nil {
				http.Error(w, "Invalid issue date", 409)
				return
			}
			json.NewEncoder(w).Encode(rotationReview{b.Wallet, old.PID.String(), next.PID.String(), old.Digest, next.Digest, issued.Unix(), next.Expiry.Unix()})
		}
	}
	mux.HandleFunc("/contacts/rotation/preview", route(false))
	mux.HandleFunc("/contacts/rotation/confirm", route(true))
}
