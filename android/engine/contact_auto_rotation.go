package engine

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const autoRotationConsent = "accept-wallet-signed-device-changes-v1"

// Local profile preference, bound to the wallet AND local peer. No preference
// or unreadable/invalid preference means manual approval. No key is stored.
func (a *App) autoRotationRecord() string {
	if a.own == nil || a.own.PID == "" || !walletPattern.MatchString(a.own.Identity.Wallet) {
		return ""
	}
	return autoRotationConsent + "\n" + a.own.Identity.Wallet + "\n" + a.own.PID.String() + "\n"
}
func (a *App) autoRotationPath() string { return filepath.Join(a.dir, ".auto-device-rotation-v1") }

// Caller holds rotationPolicyMu. The directory belongs to this local profile.
func (a *App) autoRotationEnabledLocked() bool {
	record := a.autoRotationRecord()
	if record == "" {
		return false
	}
	info, err := os.Lstat(a.autoRotationPath())
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(record)) {
		return false
	}
	f, err := os.Open(a.autoRotationPath())
	if err != nil {
		return false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 512))
	return err == nil && string(b) == record
}
func (a *App) autoRotationEnabled() bool {
	a.rotationPolicyMu.Lock()
	defer a.rotationPolicyMu.Unlock()
	return a.autoRotationEnabledLocked()
}
func (a *App) setAutoRotation(enabled bool) error {
	a.rotationPolicyMu.Lock()
	defer a.rotationPolicyMu.Unlock()
	if !enabled {
		err := os.Remove(a.autoRotationPath())
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	record := a.autoRotationRecord()
	if record == "" || !time.Now().Before(a.own.Expiry) {
		return errors.New("Valid local identity required")
	}
	f, err := os.CreateTemp(a.dir, ".rotation-policy-*")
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
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), a.autoRotationPath())
}
func (a *App) autoRotationRoutes(mux *http.ServeMux, authorized func(http.ResponseWriter, *http.Request, string) bool) {
	mux.HandleFunc("/contacts/rotation/policy", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(w, r, "POST") {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		var b struct {
			Enabled *bool  `json:"enabled"`
			Consent string `json:"consent"`
		}
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if dec.Decode(&b) != nil || b.Enabled == nil || dec.Decode(new(any)) != io.EOF || (*b.Enabled && b.Consent != autoRotationConsent) {
			http.Error(w, "Explicit rotation preference required", 400)
			return
		}
		if err := a.setAutoRotation(*b.Enabled); err != nil {
			http.Error(w, "Could not save rotation preference", 500)
			return
		}
		w.WriteHeader(204)
	})
}

// Called only with certificates independently verified by the directory path.
// Serialize opt-out against the commit. No new authorization bypass is exposed.
func (a *App) commitAutomaticRotation(c *Contact, old, next *Cert) error {
	a.rotationPolicyMu.Lock()
	defer a.rotationPolicyMu.Unlock()
	if !a.autoRotationEnabledLocked() || a.own == nil || !time.Now().Before(a.own.Expiry) {
		return errDeviceChangeDetected
	}
	if c == nil || old == nil || next == nil {
		return errors.New("Missing rotation candidate")
	}
	return a.commitRotationCertificate(c, next.Raw, old.Digest, next.Digest, true)
}

// On Android refreshContactDetect releases refreshMu before we call the normal
// rotation engine. Fetch and verify again, and require the detected pair still
// matches. A failed commit leaves the manual warning and old identity intact.
func (a *App) refreshContact(c *Contact) (bool, error) {
	changed, err := a.refreshContactDetect(c)
	if !errors.Is(err, errDeviceChangeDetected) || !a.autoRotationEnabled() {
		return changed, err
	}
	c.mu.Lock()
	if c.Entry.Status != "" || !c.deviceChangePendingLocked() {
		c.mu.Unlock()
		return changed, err
	}
	oldDigest, newDigest := c.deviceChangeOldDigest, c.deviceChange.Digest
	c.mu.Unlock()
	old, next, e := a.rotationCandidate(c)
	if e != nil {
		return false, e
	}
	if old.Digest != oldDigest || next.Digest != newDigest {
		return false, errors.New("Rotation candidate changed; retry")
	}
	if e = a.commitAutomaticRotation(c, old, next); e != nil {
		return false, e
	}
	return true, nil
}
