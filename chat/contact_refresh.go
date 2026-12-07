package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"
)

func compactContactCert(raw []byte) ([]byte, error) {
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Must be called with c.mu held. The original on-disk contact must
// still match the in-memory entry. Parent directory is user-controlled.
func persistContactRenewal(dir string, c *Contact, entry Entry) error {
	path := filepath.Join(dir, c.Cert.Identity.Wallet+".json")
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(io.LimitReader(f, 65537))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	var stored Entry
	if len(raw) > 65536 || json.Unmarshal(raw, &stored) != nil || stored.Alias != c.Entry.Alias || stored.Status != c.Entry.Status || !slices.Equal(stored.RetiredPeers, c.Entry.RetiredPeers) {
		return errors.New("stored contact differs")
	}
	a, err := compactContactCert(stored.Certificate)
	if err != nil {
		return err
	}
	b, err := compactContactCert(c.Entry.Certificate)
	if err != nil || !bytes.Equal(a, b) {
		return errors.New("stored certificate differs")
	}
	data, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".contact-renewal-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	n, err := tmp.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	if err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return replaceWindows(tmp.Name(), path)
}

// next MUST have passed verified() before this function is called.
func (a *App) applyContactRenewal(c *Contact, next *Cert) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.Entry.Status == "removed" {
		return false, errors.New("Contact removed")
	}
	if next == nil || c.Cert == nil {
		return false, errors.New("missing certificate")
	}
	if c.Cert.Digest == next.Digest {
		return false, nil
	}
	if err := checkContactRenewal(c.Cert, next, time.Now()); err != nil {
		return false, err
	}
	if !walletPattern.MatchString(c.Cert.Identity.Wallet) {
		return false, errors.New("invalid contact wallet")
	}
	entry := c.Entry
	entry.Certificate = append([]byte(nil), next.Raw...)
	if err := persistContactRenewal(a.dir, c, entry); err != nil {
		return false, fmt.Errorf("could not persist renewal: %w", err)
	}
	oldStream := c.stream
	c.stream = nil
	c.Cert = next
	c.Entry = entry
	if oldStream != nil {
		oldStream.Reset()
	}
	return true, nil
}

func (a *App) refreshContactDetect(c *Contact) (bool, error) {
	c.mu.Lock()
	if c.Entry.Status == "removed" {
		c.mu.Unlock()
		return false, errors.New("Contact removed")
	}
	old := c.Cert
	if old == nil {
		c.mu.Unlock()
		return false, errors.New("missing certificate")
	}
	wallet := old.Identity.Wallet
	c.mu.Unlock()
	raw, err := a.directory.request(http.MethodGet, wallet, nil)
	if err != nil {
		return false, err
	}
	next, err := verified(raw, a.signer)
	if err != nil {
		return false, err
	}
	if next.PID != old.PID {
		return false, a.noteVerifiedDeviceChange(c, old, next)
	}
	updated, err := a.applyContactRenewal(c, next)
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

func (a *App) contactRefreshLoop() {
	if a.directory == nil {
		return
	}
	for time.Now().Before(a.own.Expiry) {
		changed, failed, detected := 0, 0, 0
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
				detected++
			} else if err != nil {
				failed++
			} else if updated {
				changed++
			}
			// One worker; at most about 30 requests/minute per client.
			time.Sleep(2 * time.Second)
		}
		if changed != 0 || failed != 0 || detected != 0 {
			log.Printf("Contact refresh: updated=%d failed=%d device_changes=%d", changed, failed, detected)
		}
		time.Sleep(5 * time.Minute)
	}
}
