package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const ownPublicationConsent = "publish-renewals-for-this-device-v1"

var errDirectoryNotPublished = errors.New("Wallet not published in directory")

type ownPublicationControl struct {
	mu       sync.Mutex // serializes opt-out and conditional PUT
	statusMu sync.Mutex
	status   string
}

func (a *App) ownPublicationRecord() string {
	if a.own == nil || a.directory == nil || a.own.PID == "" || !walletPattern.MatchString(a.own.Identity.Wallet) {
		return ""
	}
	return ownPublicationConsent + "\n" + a.directory.base + "\n" + a.own.Identity.Network + "\n" + a.own.Identity.Genesis + "\n" + a.own.Identity.Wallet + "\n" + a.own.PID.String() + "\n"
}
func (a *App) ownPublicationPath() string { return filepath.Join(a.dir, ".auto-own-publication-v1") }

// Atomic replacement of the record means readers see either complete policy.
// Missing, unreadable or malformed preference fails closed.
func (a *App) ownPublicationEnabled() bool {
	expected := a.ownPublicationRecord()
	if expected == "" {
		return false
	}
	st, err := os.Lstat(a.ownPublicationPath())
	if err != nil || !st.Mode().IsRegular() || st.Size() != int64(len(expected)) {
		return false
	}
	f, err := os.Open(a.ownPublicationPath())
	if err != nil {
		return false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(len(expected))+1))
	return err == nil && string(b) == expected
}
func (a *App) setOwnPublication(enabled bool) error {
	a.ownPublication.mu.Lock()
	defer a.ownPublication.mu.Unlock()
	if !enabled {
		err := os.Remove(a.ownPublicationPath())
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		a.setOwnPublicationStatus("disabled")
		return nil
	}
	record := a.ownPublicationRecord()
	if record == "" || !time.Now().Before(a.own.Expiry) {
		return errors.New("Valid local identity and directory required")
	}
	f, err := os.CreateTemp(a.dir, ".own-publication-policy-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	n, err := f.WriteString(record)
	if err == nil && n != len(record) {
		err = io.ErrShortWrite
	}
	if err == nil {
		err = f.Sync()
	}
	ce := f.Close()
	if err != nil {
		return err
	}
	if ce != nil {
		return ce
	}
	if err = replaceWindows(f.Name(), a.ownPublicationPath()); err != nil {
		return err
	}
	a.setOwnPublicationStatus("checking")
	return nil
}
func (a *App) setOwnPublicationStatus(s string) {
	a.ownPublication.statusMu.Lock()
	a.ownPublication.status = s
	a.ownPublication.statusMu.Unlock()
}
func (a *App) ownPublicationStatus() string {
	if !a.ownPublicationEnabled() {
		return "disabled"
	}
	a.ownPublication.statusMu.Lock()
	defer a.ownPublication.statusMu.Unlock()
	if a.ownPublication.status == "" || a.ownPublication.status == "disabled" {
		return "checking"
	}
	return a.ownPublication.status
}

// The server checks exact raw bytes under its write lock. Never fall back to a
// legacy PUT on any status, including 404/409/412/428 or network failure.
func (d *Directory) publishConditional(wallet string, previous, next []byte) error {
	if !walletPattern.MatchString(wallet) || len(previous) == 0 || len(previous) > maxCert || len(next) == 0 || len(next) > maxCert {
		return errors.New("Invalid conditional publication")
	}
	req, err := http.NewRequest(http.MethodPut, d.base+"/v1/identities/"+wallet+"/auto-publish", bytes.NewReader(next))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("If-Match", fmt.Sprintf("\"%x\"", sha256.Sum256(previous)))
	res, err := d.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 && res.StatusCode != 201 {
		return fmt.Errorf("Conditional publication rejected (HTTP %d)", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxCert+1))
	if err != nil || len(b) > maxCert {
		return errors.New("Invalid publication response")
	}
	return nil
}

// Input certificates have already been independently signature-verified.
func ownPublicationDecision(local, remote *Cert, now time.Time) string {
	if local == nil || !now.Before(local.Expiry) {
		return "local_expired"
	}
	if remote == nil || !now.Before(remote.Expiry) || remote.Identity.Wallet != local.Identity.Wallet || remote.Identity.Network != chain || local.Identity.Network != chain || remote.Identity.Genesis != genesis || local.Identity.Genesis != genesis {
		return "verification_failed"
	}
	if remote.PID == "" || local.PID == "" || remote.PID != local.PID {
		return "device_conflict"
	}
	if local.Digest == remote.Digest && local.Digest != "" {
		return "published"
	}
	// A renewal must extend expiry as well as increase the signed issuance date.
	if checkContactRenewal(remote, local, now) != nil {
		return "manual_required"
	}
	if !local.Expiry.After(remote.Expiry) {
		return "manual_required"
	}
	return "update"
}

func (a *App) syncOwnPublication(verify func([]byte) (*Cert, error)) string {
	if !a.ownPublicationEnabled() {
		return "disabled"
	}
	if a.own == nil || !time.Now().Before(a.own.Expiry) {
		return "local_expired"
	}
	raw, err := a.directory.request(http.MethodGet, a.own.Identity.Wallet, nil)
	if errors.Is(err, errDirectoryNotPublished) {
		return "manual_required"
	}
	if err != nil {
		return "directory_unavailable"
	}
	remote, err := verify(raw)
	if err != nil {
		return "verification_failed"
	}
	decision := ownPublicationDecision(a.own, remote, time.Now())
	if decision != "update" {
		return decision
	}
	a.ownPublication.mu.Lock()
	if !a.ownPublicationEnabled() {
		a.ownPublication.mu.Unlock()
		return "disabled"
	}
	if !time.Now().Before(a.own.Expiry) {
		a.ownPublication.mu.Unlock()
		return "local_expired"
	}
	err = a.directory.publishConditional(a.own.Identity.Wallet, raw, a.own.Raw)
	a.ownPublication.mu.Unlock()
	if err != nil {
		return "update_rejected"
	}
	raw, err = a.directory.request(http.MethodGet, a.own.Identity.Wallet, nil)
	if err != nil {
		return "verification_pending"
	}
	remote, err = verify(raw)
	if err != nil {
		return "verification_failed"
	}
	decision = ownPublicationDecision(a.own, remote, time.Now())
	if decision == "update" {
		return "verification_pending"
	}
	return decision
}
func (a *App) ownPublicationLoop() {
	var last time.Time
	for {
		if !a.ownPublicationEnabled() {
			last = time.Time{}
		} else if last.IsZero() || time.Since(last) >= 5*time.Minute {
			last = time.Now()
			a.setOwnPublicationStatus(a.syncOwnPublication(func(raw []byte) (*Cert, error) { return verified(raw, a.signer) }))
		}
		time.Sleep(15 * time.Second)
	}
}
func (a *App) ownPublicationRoutes(mux *http.ServeMux, authorized func(http.ResponseWriter, *http.Request, string) bool) {
	mux.HandleFunc("/directory/auto-publication-policy", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(w, r, "POST") {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		var b struct {
			Enabled *bool  `json:"enabled"`
			Consent string `json:"consent"`
		}
		d := json.NewDecoder(r.Body)
		d.DisallowUnknownFields()
		if d.Decode(&b) != nil || b.Enabled == nil || d.Decode(new(any)) != io.EOF || (*b.Enabled && b.Consent != ownPublicationConsent) {
			http.Error(w, "Explicit publication consent required", 400)
			return
		}
		if err := a.setOwnPublication(*b.Enabled); err != nil {
			http.Error(w, "Could not save publication preference", 500)
			return
		}
		w.WriteHeader(204)
	})
}
