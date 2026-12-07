package main

import (
	"encoding/json"
	"net/http"
	"regexp"
)

// Never attach a retired queue to a live Contact. Read one authenticated archive
// at a time; no file writes, network requests, receipt changes or retries.
var archivePeerPattern = regexp.MustCompile(`^12D3KooW[1-9A-HJ-NP-Za-km-z]{44}$`)

func (a *App) retiredArchiveRoutes(mux *http.ServeMux, authorized func(http.ResponseWriter, *http.Request, string) bool) {
	mux.HandleFunc("/contacts/rotation/archive", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(w, r, "POST") {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 2048)
		var b struct {
			Wallet string `json:"wallet"`
			PeerID string `json:"peer_id"`
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil || !walletPattern.MatchString(b.Wallet) || !archivePeerPattern.MatchString(b.PeerID) {
			http.Error(w, "Invalid archive request", 400)
			return
		}
		c := a.get(b.Wallet)
		if c == nil {
			http.Error(w, "Unknown wallet", 404)
			return
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		retired := false
		if c.Cert != nil && c.Cert.Identity.Wallet == b.Wallet && c.Cert.PID.String() != b.PeerID && validRetiredPeers(c.Entry.RetiredPeers, c.Cert.PID) {
			for _, id := range c.Entry.RetiredPeers {
				if id == b.PeerID {
					retired = true
					break
				}
			}
		}
		if !retired {
			http.Error(w, "Unknown retired peer", 404)
			return
		}
		if c.history == nil {
			http.Error(w, "Encrypted storage unavailable", 503)
			return
		}
		id := b.Wallet + "/" + b.PeerID
		if c.Entry.RetiredPeers[0] == b.PeerID {
			id = b.Wallet
		}
		messages, err := c.history.load(id)
		if err != nil {
			http.Error(w, "Archive authentication or read failed; original retained", 503)
			return
		}
		h := c.history
		q, err := openOutbox(h, id)
		if err != nil {
			http.Error(w, "Archive authentication or read failed; original retained", 503)
			return
		}
		i, err := openInbox(h, id)
		if err != nil {
			http.Error(w, "Archive authentication or read failed; original retained", 503)
			return
		}
		messages = append(messages, i.state.Recent...)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"wallet": b.Wallet, "peer_id": b.PeerID, "messages": messages, "outbox": q.records})
	})
}
