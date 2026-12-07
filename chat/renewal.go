package main

import (
	"encoding/json"
	"errors"
	"time"
)

func certificateIssuedAt(c *Cert) (time.Time, error) {
	var envelope struct {
		Identity struct {
			IssuedAt int64 `json:"issued_at"`
		} `json:"identity"`
	}

	if c == nil {
		return time.Time{}, errors.New("missing certificate")
	}

	if err := json.Unmarshal(c.Raw, &envelope); err != nil {
		return time.Time{}, err
	}

	if envelope.Identity.IssuedAt <= 0 {
		return time.Time{}, errors.New("invalid issued_at")
	}

	return time.Unix(envelope.Identity.IssuedAt, 0), nil
}

// Both certificates must already belong to authenticated
// identities. This function does not verify signatures.
func checkContactRenewal(old, next *Cert, now time.Time) error {
	if old == nil || next == nil {
		return errors.New("missing certificate")
	}

	if old.Identity.Wallet != next.Identity.Wallet {
		return errors.New("wallet mismatch")
	}

	if old.PID == "" || old.PID != next.PID {
		return errors.New("Peer ID change requires separate authorization")
	}

	if old.Identity.Network != next.Identity.Network ||
		next.Identity.Network != chain ||
		old.Identity.Genesis != next.Identity.Genesis ||
		next.Identity.Genesis != genesis {
		return errors.New("network or genesis mismatch")
	}

	previous, err := certificateIssuedAt(old)
	if err != nil {
		return err
	}

	issued, err := certificateIssuedAt(next)
	if err != nil {
		return err
	}

	if !issued.After(previous) {
		return errors.New("certificate rollback or duplicate rejected")
	}

	if issued.After(now.Add(60 * time.Second)) {
		return errors.New("certificate issued in the future")
	}

	if !next.Expiry.After(now) {
		return errors.New("renewed certificate expired")
	}

	if !next.Expiry.After(old.Expiry) {
		return errors.New("certificate expiry not extended")
	}

	if !next.Expiry.After(issued) ||
		next.Expiry.After(issued.Add(30*24*time.Hour)) {
		return errors.New("invalid certificate duration")
	}

	return nil
}
