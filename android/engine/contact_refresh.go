package engine

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// applyContactCertificate accepts only a strictly newer, independently verified
// certificate for the same wallet and peer. Peer rotation is not renewal.
func (a *App) applyContactCertificate(c *Contact, next *Cert) (bool, error) {
	c.mu.Lock()
	old := c.Cert
	if c.Entry.Status == "removed" {
		c.mu.Unlock()
		return false, errors.New("Restore contact first")
	}
	if next.Identity.Wallet != old.Identity.Wallet || next.PID != old.PID ||
		next.Identity.Network != old.Identity.Network || next.Identity.Genesis != old.Identity.Genesis {
		c.mu.Unlock()
		return false, errors.New("Renewal identity mismatch")
	}
	if !time.Now().Before(next.Expiry) {
		c.mu.Unlock()
		return false, errors.New("Renewal certificate expired")
	}
	if next.Digest == old.Digest {
		c.mu.Unlock()
		return false, nil
	}
	if next.Identity.Issued <= old.Identity.Issued {
		c.mu.Unlock()
		return false, errors.New("Renewal rollback or timestamp conflict")
	}
	e := c.Entry
	e.Certificate = append([]byte(nil), next.Raw...)
	raw, err := json.MarshalIndent(e, "", "  ")
	if err == nil {
		err = replaceContactFile(a.dir, old.Identity.Wallet, raw)
	}
	if err != nil {
		c.mu.Unlock()
		return false, errors.New("Could not save renewed contact")
	}
	// Swap only after durable file write; invalidate the old stream under lock.
	c.Entry.Certificate = e.Certificate
	c.Cert = next
	oldStream := c.stream
	c.stream = nil
	c.mu.Unlock()
	if oldStream != nil {
		_ = oldStream.Reset()
	}
	return true, nil
}

func replaceContactFile(dir, wallet string, raw []byte) error {
	if !walletPattern.MatchString(wallet) {
		return errors.New("Invalid contact wallet")
	}
	f, err := os.CreateTemp(dir, ".renewal-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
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
	// Android/Linux: same-directory rename replaces the existing file atomically.
	return os.Rename(f.Name(), filepath.Join(dir, wallet+".json"))
}

func (a *App) refreshContactDetect(c *Contact) (bool, error) {
	if a.directory == nil {
		return false, errors.New("Directory not configured")
	}
	if !c.refreshMu.TryLock() {
		return false, errors.New("Contact refresh already in progress; retry")
	}
	defer c.refreshMu.Unlock()
	old := c.snapshot()
	raw, err := a.directory.request(http.MethodGet, old.Identity.Wallet, nil)
	if err != nil {
		return false, err
	}
	next, err := verified(raw)
	if err != nil {
		return false, err
	}
	if next.PID != old.PID {
		return false, a.noteVerifiedDeviceChange(c, old, next)
	}
	updated, err := a.applyContactCertificate(c, next)
	if err == nil {
		c.mu.Lock()
		if c.Cert != nil && c.Cert.Digest == next.Digest {
			c.deviceChange = nil
			c.deviceChangeOldDigest = ""
		}
		c.mu.Unlock()
	}
	return updated, err
}

// Refresh disconnected and soon-expiring contacts, without changing aliases or
// relaxing the existing TLS and wallet-signature checks. Requests are sequential.
func (a *App) contactRefreshLoop() {
	if a.directory == nil {
		return
	}
	for {
		if !time.Now().Before(a.own.Expiry) {
			return
		}
		automatic := a.autoRotationEnabled()
		for _, c := range a.list() {
			c.mu.Lock()
			eligible := c.Entry.Status != "removed" && (c.stream == nil || time.Until(c.Cert.Expiry) <= 24*time.Hour || (automatic && c.Entry.Status == ""))
			c.mu.Unlock()
			if !eligible {
				continue
			}
			updated, err := a.refreshContact(c)
			if errors.Is(err, errDeviceChangeDetected) {
				log.Println("Verified contact device change detected; approval required")
			} else if err != nil {
				log.Println("Contact refresh failed:", err)
			} else if updated {
				log.Println("Contact certificate refreshed")
			}
			time.Sleep(2 * time.Second)
		}
		time.Sleep(30 * time.Second)
	}
}
