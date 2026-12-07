package engine

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

func validContactStatus(s string) bool { return s == "" || s == "archived" || s == "removed" }

func validNewAlias(s string) bool {
	if len(s) == 0 || len(s) > 80 || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	return true
}

// Serialize alias uniqueness checks with install. Always lock App before Contact.
// Keep the signed certificate and wallet-indexed encrypted history unchanged.
func (a *App) changeContact(wallet, action, alias string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	c := a.contacts[wallet]
	if c == nil {
		return errors.New("Unknown wallet")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	next := c.Entry
	switch action {
	case "rename":
		if next.Status == "removed" {
			return errors.New("Restore contact first")
		}
		alias = strings.TrimSpace(alias)
		if !validNewAlias(alias) {
			return errors.New("Alias must be 1-80 bytes without control characters")
		}
		for _, other := range a.contacts {
			if other == c {
				continue
			}
			other.mu.Lock()
			same := strings.EqualFold(other.Entry.Alias, alias)
			other.mu.Unlock()
			if same {
				return errors.New("Local alias already used")
			}
		}
		next.Alias = alias
	case "archive":
		if next.Status == "removed" {
			return errors.New("Restore contact first")
		}
		next.Status = "archived"
	case "restore":
		next.Status = ""
	case "remove":
		next.Status = "removed"
	default:
		return errors.New("Invalid action")
	}
	if next.Alias == c.Entry.Alias && next.Status == c.Entry.Status {
		return nil
	}
	if !walletPattern.MatchString(wallet) || wallet != c.Cert.Identity.Wallet {
		return errors.New("Invalid contact wallet")
	}
	if err := persistManagedContact(a.dir, wallet, next); err != nil {
		return err
	}
	c.Entry = next
	if next.Status == "removed" && c.stream != nil {
		s := c.stream
		c.stream = nil
		s.Reset()
	}
	return nil
}

func (a *App) contactManagerRoutes(mux *http.ServeMux, authorized func(http.ResponseWriter, *http.Request, string) bool) {
	mux.HandleFunc("/contacts/manage", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(w, r, "POST") {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 2048)
		var b struct {
			Wallet string `json:"wallet"`
			Action string `json:"action"`
			Alias  string `json:"alias"`
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil || !walletPattern.MatchString(b.Wallet) {
			http.Error(w, "Invalid request", 400)
			return
		}
		c := a.get(b.Wallet)
		if c == nil {
			http.Error(w, "Unknown wallet", 404)
			return
		}
		switch b.Action {
		case "refresh":
			if a.directory == nil {
				http.Error(w, "Directory not configured", 503)
				return
			}
			if _, err := a.refreshContact(c); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
		case "reconnect":
			c.mu.Lock()
			if c.Entry.Status == "removed" {
				c.mu.Unlock()
				http.Error(w, "Restore contact first", 400)
				return
			}
			if !c.alive() {
				c.mu.Unlock()
				http.Error(w, "Refresh expired certificate first", 400)
				return
			}
			if c.stream != nil {
				s := c.stream
				c.stream = nil
				s.Reset()
			}
			c.mu.Unlock()
			// Existing loop reconnects only from the designated dialing peer.
		default:
			if err := a.changeContact(b.Wallet, b.Action, b.Alias); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
		}
		w.WriteHeader(204)
	})
}

func persistManagedContact(dir, wallet string, e Entry) error {
	if _, err := os.Stat(filepath.Join(dir, wallet+".json")); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	return replaceContactFile(dir, wallet, raw)
}
