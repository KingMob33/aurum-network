package engine

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/protocol/circuitv2/client"
	ma "github.com/multiformats/go-multiaddr"
)

const proto = "/aurum/chat/0.6.0"
const chain = "aurum-testnet-2"
const genesis = "cfc0e1d7630db99a12ea6b6504e541aa0eaf6b51a1213d15685e42e77ca2af45"
const maxCert = 8192

//go:embed index.html
var page string

type Cert struct {
	Identity struct {
		Wallet  string          `json:"wallet"`
		Peer    string          `json:"peer_id"`
		Network string          `json:"network"`
		Genesis string          `json:"genesis"`
		Issued  int64           `json:"issued_at"`
		Expires json.RawMessage `json:"expires_at"`
	} `json:"identity"`
	Raw    []byte    `json:"-"`
	Digest string    `json:"-"`
	Expiry time.Time `json:"-"`
	PID    peer.ID   `json:"-"`
}

// Verify the same certificate format in-process, without a CLI or keyring.
func verified(raw []byte) (*Cert, error) {
	if len(raw) == 0 || len(raw) > maxCert {
		return nil, errors.New("Invalid certificate size")
	}
	if err := verifyIdentity(raw); err != nil {
		return nil, err
	}
	var c Cert
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, errors.New("Invalid certificate JSON")
	}
	if c.Identity.Network != chain || c.Identity.Genesis != genesis || !strings.HasPrefix(c.Identity.Wallet, "aur1") {
		return nil, errors.New("Wrong network, genesis or wallet")
	}
	p, err := peer.Decode(c.Identity.Peer)
	if err != nil || p.String() != c.Identity.Peer {
		return nil, errors.New("Invalid Peer ID")
	}
	c.PID = p
	var unix int64
	if json.Unmarshal(c.Identity.Expires, &unix) == nil && unix > 0 {
		c.Expiry = time.Unix(unix, 0)
	} else {
		var t string
		if json.Unmarshal(c.Identity.Expires, &t) != nil {
			return nil, errors.New("Invalid expiry")
		}
		c.Expiry, err = time.Parse(time.RFC3339Nano, t)
		if err != nil {
			return nil, errors.New("Invalid expiry")
		}
	}
	if !time.Now().Before(c.Expiry) {
		return nil, errors.New("Certificate expired")
	}
	// Marshal the generic JSON to canonicalize whitespace and object key order.
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var obj interface{}
	if err = d.Decode(&obj); err != nil {
		return nil, err
	}
	canon, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	c.Digest = fmt.Sprintf("%x", sha256.Sum256(canon))
	c.Raw = append([]byte(nil), raw...)
	return &c, nil
}

type Entry struct {
	Alias        string          `json:"alias"`
	Certificate  json.RawMessage `json:"certificate"`
	Status       string          `json:"status,omitempty"`
	RetiredPeers []string        `json:"retired_peers,omitempty"`
}
type Contact struct {
	autoDeviceChangedPeer           string // guarded by mu; transient notification
	deviceChange                    *Cert  // last verified replacement, in-memory only
	deviceChangeOldDigest           string // guarded by mu
	Entry                           Entry
	Cert                            *Cert
	mu                              sync.Mutex
	stream                          network.Stream
	messages                        []Message
	dialing                         bool
	history                         *chatHistory
	historyBlocked                  bool
	refreshMu                       sync.Mutex
	outbox                          *Outbox
	inbox                           *Inbox
	outboxError, flushing, reliable bool
	retryAt                         time.Time
}

func (c *Contact) add(dir, text string) {
	c.messages = append(c.messages, Message{dir, text, time.Now().UTC().Format(time.RFC3339Nano)})
	if len(c.messages) > chatHistoryLimit {
		c.messages = append([]Message(nil), c.messages[len(c.messages)-chatHistoryLimit:]...)
	}
	// Caller holds the contact lock. Never overwrite an unreadable history.
	if !c.historyBlocked && c.history != nil {
		if err := c.history.save(c.historyID(), c.messages); err != nil {
			c.historyBlocked = true
			historyFailure.Store(true)
		}
	}
}
func (c *Contact) historyID() string { return c.Cert.Identity.Wallet + "/" + c.Cert.PID.String() }

// Call alive and historyID only with mu held (or before publishing the Contact).
func (c *Contact) alive() bool { return time.Now().Before(c.Cert.Expiry) }
func (c *Contact) snapshot() *Cert {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.Cert // immutable after verified()
}
func (c *Contact) attach(s network.Stream, scan *bufio.Scanner, own, expected *Cert, reliable bool) {
	c.mu.Lock()
	if c.Entry.Status == "removed" || c.stream != nil || c.Cert != expected || !c.alive() || !time.Now().Before(own.Expiry) {
		c.mu.Unlock()
		s.Reset()
		return
	}
	c.stream = s
	c.reliable = reliable
	c.retryAt = time.Time{}
	c.mu.Unlock()
	go func() {
		defer func() {
			c.mu.Lock()
			if c.stream == s {
				c.stream = nil
			}
			c.mu.Unlock()
			s.Close()
		}()
		for scan.Scan() {
			var msg string
			if !reliable && (json.Unmarshal(scan.Bytes(), &msg) != nil || len(msg) > 2000 || strings.TrimSpace(msg) == "") {
				s.Reset()
				return
			}
			c.mu.Lock()
			if c.Entry.Status == "removed" || c.stream != s || c.Cert != expected || !c.alive() || !time.Now().Before(own.Expiry) {
				c.mu.Unlock()
				s.Reset()
				return
			}
			if reliable {
				if e := c.handleReceipt(scan.Bytes(), s); e != nil {
					c.outboxError = true
					c.mu.Unlock()
					s.Reset()
					return
				}
			} else {
				c.add("in", msg)
			}
			c.mu.Unlock()
		}
	}()
}

var errContactPeerChanged = errors.New("Contact peer changed; refresh and review the recipient")

func (c *Contact) send(text string, own *Cert, expectedPeer string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if expectedPeer != c.Cert.PID.String() {
		return errContactPeerChanged
	}
	if c.Entry.Status != "" || !c.alive() || !time.Now().Before(own.Expiry) || c.outbox == nil {
		return errors.New("Contact inactive, certificate expired or outbox unavailable")
	}
	if err := c.outbox.enqueue(text); err != nil {
		return err
	}
	return nil
}

func (c *Contact) flushOutbox(own *Cert) {
	c.mu.Lock()
	defer c.mu.Unlock()
	defer func() { c.flushing = false }()
	if c.Entry.Status != "" || c.stream == nil || !c.alive() || !time.Now().Before(own.Expiry) || !c.readyToFlush() {
		return
	}
	s := c.stream
	if c.reliable {
		c.retryAt = time.Now().Add(12 * time.Second)
		frame, e := c.outbox.prepareReliable()
		if e == nil {
			e = writeReceiptFrame(s, frame)
		}
		c.outboxError = e != nil
		if e != nil {
			c.stream = nil
			s.Reset()
		}
		return
	}
	// No bytes are attempted before a deadline is successfully set.
	if err := s.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil {
		c.stream = nil
		s.Reset()
		return
	}
	err := c.outbox.transmitOne(func(text string) error {
		raw, _ := json.Marshal(text)
		frame := string(raw) + "\n"
		n, err := io.WriteString(s, frame)
		if err == nil && n != len(frame) {
			err = io.ErrShortWrite
		}
		if err != nil {
			c.stream = nil
			s.Reset()
		}
		return err
	})
	c.outboxError = err != nil
	if err != nil {
		log.Println("Outbox attempt incomplete; inspect message status (no automatic retry of ambiguous writes)")
	}
}

type App struct {
	ownPublication   ownPublicationControl
	rotationPolicyMu sync.Mutex
	mu               sync.RWMutex
	contacts         map[string]*Contact
	own              *Cert
	dir              string
	h                host.Host
	relay            *peer.AddrInfo
	relayAddr        ma.Multiaddr
	directory        *Directory
	history          *chatHistory
}

func (a *App) list() []*Contact {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]*Contact, 0, len(a.contacts))
	for _, c := range a.contacts {
		out = append(out, c)
	}
	return out
}
func (a *App) get(wallet string) *Contact {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.contacts[wallet]
}
func (a *App) byPeer(p peer.ID) *Contact {
	a.mu.RLock()
	defer a.mu.RUnlock()
	for _, c := range a.contacts {
		c.mu.Lock()
		match := c.Cert.PID == p && c.Entry.Status != "removed"
		c.mu.Unlock()
		if match {
			return c
		}
	}
	return nil
}
func (a *App) install(e Entry, persist bool) error {
	if !validContactStatus(e.Status) || (persist && e.Status != "") {
		return errors.New("Invalid contact status")
	}
	e.Alias = strings.TrimSpace(e.Alias)
	if !validNewAlias(e.Alias) {
		return errors.New("Alias must be 1-80 bytes")
	}
	c, err := verified(e.Certificate)
	if err != nil {
		return err
	}
	if (persist && len(e.RetiredPeers) != 0) || !validRetiredPeers(e.RetiredPeers, c.PID) {
		return errors.New("Invalid retired peer archive")
	}
	if c.PID == a.own.PID || c.Identity.Wallet == a.own.Identity.Wallet {
		return errors.New("Cannot add your own identity")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.contacts[c.Identity.Wallet]; ok {
		return errors.New("Wallet already in contacts")
	}
	if len(a.contacts) >= 100 {
		return errors.New("Contact limit reached")
	}
	for _, other := range a.contacts {
		other.mu.Lock()
		samePeer := other.Cert.PID == c.PID
		for _, id := range other.Entry.RetiredPeers {
			if id == c.PID.String() {
				samePeer = true
			}
		}
		for _, id := range e.RetiredPeers {
			if id == other.Cert.PID.String() {
				samePeer = true
			}
		}
		sameAlias := strings.EqualFold(other.Entry.Alias, e.Alias)
		other.mu.Unlock()
		if samePeer {
			return errors.New("Peer already assigned to another wallet")
		}
		if sameAlias {
			return errors.New("Local alias already used")
		}
	}
	contact := &Contact{Entry: e, Cert: c, history: a.history}
	if a.history != nil {
		h := receiptStorage(a.history)
		contact.outbox, err = openOutbox(h, contact.historyID())
		if err != nil {
			return err
		}
		contact.inbox, err = openInbox(h, contact.historyID())
		if err != nil {
			return err
		}
	}
	if persist {
		raw, err := json.MarshalIndent(e, "", "  ")
		if err != nil {
			return err
		}
		f, err := os.OpenFile(filepath.Join(a.dir, c.Identity.Wallet+".json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = f.Write(raw)
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			os.Remove(f.Name())
			return errors.New("Could not save contact")
		}
	}
	if a.history != nil {
		messages, err := a.history.load(contact.historyID())
		if err != nil {
			contact.historyBlocked = true
			historyFailure.Store(true)
		} else {
			contact.messages = messages
		}
	}
	a.contacts[c.Identity.Wallet] = contact
	return nil
}

// The Noise connection proves possession of the certified libp2p key.
// The mutual handshake additionally pins the exact signed wallet certificate.
type Hello struct {
	Digest   string `json:"certificate_sha256"`
	Reliable bool   `json:"receipt_v1,omitempty"`
}

func (a *App) handshake(c *Contact, s network.Stream, initiator bool) error {
	expected := c.snapshot()
	if s.Conn().RemotePeer() != expected.PID || !strings.Contains(s.Conn().RemoteMultiaddr().String(), "/p2p-circuit") || !time.Now().Before(expected.Expiry) || !time.Now().Before(a.own.Expiry) {
		return errors.New("Untrusted peer or route")
	}
	if err := s.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return err
	}
	scan := bufio.NewScanner(s)
	scan.Buffer(make([]byte, 4096), 16384)
	reliable := false
	write := func() error {
		raw, _ := json.Marshal(Hello{Digest: a.own.Digest, Reliable: true})
		_, err := io.WriteString(s, string(raw)+"\n")
		return err
	}
	read := func() error {
		if !scan.Scan() {
			return errors.New("Missing identity handshake")
		}
		var hello Hello
		if json.Unmarshal(scan.Bytes(), &hello) != nil || hello.Digest != expected.Digest {
			return errors.New("Certificate mismatch")
		}
		reliable = hello.Reliable
		return nil
	}
	if initiator {
		if err := write(); err != nil {
			return err
		}
		if err := read(); err != nil {
			return err
		}
	} else {
		if err := read(); err != nil {
			return err
		}
		if err := write(); err != nil {
			return err
		}
	}
	if err := s.SetDeadline(time.Time{}); err != nil {
		return err
	}
	c.attach(s, scan, a.own, expected, reliable)
	return nil
}
func (a *App) reserve() {
	var renew time.Time
	for {
		if !time.Now().Before(a.own.Expiry) {
			return
		}
		if time.Now().After(renew) || a.h.Network().Connectedness(a.relay.ID) != network.Connected {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			err := a.h.Connect(ctx, *a.relay)
			if err == nil {
				res, e := client.Reserve(ctx, a.h, *a.relay)
				err = e
				if e == nil {
					renew = time.Now().Add(time.Until(res.Expiration) / 2)
					log.Println("Relay reservation OK")
				}
			}
			cancel()
			if err != nil {
				renew = time.Time{}
				log.Println("Relay reservation retry:", err)
			}
		}
		time.Sleep(10 * time.Second)
	}
}
func (a *App) dial(c *Contact) {
	expected := c.snapshot()
	defer func() { c.mu.Lock(); c.dialing = false; c.mu.Unlock() }()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := a.h.Connect(ctx, *a.relay); err != nil {
		return
	}
	circuit, err := ma.NewMultiaddr(a.relayAddr.String() + "/p2p-circuit/p2p/" + expected.PID.String())
	if err != nil {
		return
	}
	dest, err := peer.AddrInfoFromP2pAddr(circuit)
	if err != nil {
		return
	}
	ctx = network.WithAllowLimitedConn(ctx, "aurum-chat-v06")
	if err = a.h.Connect(ctx, *dest); err != nil {
		return
	}
	s, err := a.h.NewStream(ctx, expected.PID, proto)
	if err != nil {
		return
	}
	if err = a.handshake(c, s, true); err != nil {
		s.Reset()
		log.Println("Identity handshake rejected:", err)
	}
}
func (a *App) loop() {
	for {
		for _, c := range a.list() {
			c.mu.Lock()
			if c.Entry.Status == "removed" || !c.alive() || !time.Now().Before(a.own.Expiry) {
				if c.stream != nil {
					c.stream.Reset()
					c.stream = nil
				}
				c.mu.Unlock()
				continue
			}
			if c.stream == nil && !c.dialing && a.h.ID().String() < c.Cert.PID.String() {
				c.dialing = true
				go a.dial(c)
			}
			if c.Entry.Status == "" && c.stream != nil && !c.flushing && c.readyToFlush() {
				c.flushing = true
				go c.flushOutbox(a.own)
			}
			c.mu.Unlock()
		}
		time.Sleep(4 * time.Second)
	}
}

func (a *App) handler(address string) (http.Handler, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	token := fmt.Sprintf("%x", secret)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" || r.Method != "GET" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, strings.ReplaceAll(page, "__TOKEN__", token))
	})
	authorized := func(w http.ResponseWriter, r *http.Request, method string) bool {
		if r.Method != method || r.Header.Get("X-Aurum-Token") != token {
			http.Error(w, "Forbidden", 403)
			return false
		}
		return true
	}
	a.directoryRoutes(mux, authorized)
	a.contactManagerRoutes(mux, authorized)
	a.rotationRoutes(mux, authorized)
	a.autoRotationRoutes(mux, authorized)
	a.ownPublicationRoutes(mux, authorized)
	a.retiredArchiveRoutes(mux, authorized)
	mux.HandleFunc("/state", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(w, r, "GET") {
			return
		}
		type View struct {
			AutoDeviceChanged    bool            `json:"auto_device_changed"`
			DeviceChangeDetected bool            `json:"device_change_detected"`
			Alias                string          `json:"alias"`
			Wallet               string          `json:"wallet"`
			PeerID               string          `json:"peer_id"`
			Connected            bool            `json:"connected"`
			Expired              bool            `json:"expired"`
			Messages             []Message       `json:"messages"`
			HistoryError         bool            `json:"history_error"`
			Status               string          `json:"status,omitempty"`
			Outbox               []QueuedMessage `json:"outbox"`
			OutboxError          bool            `json:"outbox_error"`
			ReceiptCapable       bool            `json:"receipt_capable"`
			RetiredPeers         []string        `json:"retired_peers,omitempty"`
		}
		v := make([]View, 0)
		for _, c := range a.list() {
			c.mu.Lock()
			var queued []QueuedMessage
			if c.outbox != nil {
				queued = append([]QueuedMessage(nil), c.outbox.records...)
			}
			v = append(v, View{c.autoDeviceChangedPeer == c.Cert.PID.String(), c.deviceChangePendingLocked(), c.Entry.Alias, c.Cert.Identity.Wallet, c.Cert.PID.String(), c.Entry.Status != "removed" && c.stream != nil && c.alive() && time.Now().Before(a.own.Expiry), !c.alive(), c.visibleMessages(), c.historyBlocked, c.Entry.Status, queued, c.outboxError, c.stream != nil && c.reliable, append([]string(nil), c.Entry.RetiredPeers...)})
			c.mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"wallet": a.own.Identity.Wallet, "peer_id": a.own.PID.String(), "identity_expires_at": a.own.Expiry.Unix(), "identity_status": identityExpiryStatus(a.own.Expiry, time.Now()), "expired": !time.Now().Before(a.own.Expiry), "contacts": v, "directory": a.directory != nil, "auto_device_rotation": a.autoRotationEnabled(), "auto_own_publication": a.ownPublicationEnabled(), "own_publication_status": a.ownPublicationStatus()})
	})
	mux.HandleFunc("/contacts", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(w, r, "POST") {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16384)
		var e Entry
		if json.NewDecoder(r.Body).Decode(&e) != nil {
			http.Error(w, "Invalid contact", 400)
			return
		}
		if err := a.install(e, true); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/history/clear", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(w, r, "POST") {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		var b struct {
			Wallet string `json:"wallet"`
			PeerID string `json:"peer_id"`
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil {
			http.Error(w, "Invalid request", 400)
			return
		}
		c := a.get(b.Wallet)
		if c == nil {
			http.Error(w, "Unknown wallet", 404)
			return
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if b.PeerID != c.Cert.PID.String() {
			http.Error(w, errContactPeerChanged.Error(), 409)
			return
		}
		if c.outbox != nil && c.outbox.unresolved() {
			http.Error(w, "Pending or uncertain outbox messages retained; history clear blocked", 409)
			return
		}
		if c.historyBlocked || c.history == nil || c.inbox == nil || c.outbox == nil {
			http.Error(w, "Encrypted storage unavailable", 503)
			return
		}
		if e := c.history.save(c.historyID(), []Message{}); e != nil {
			http.Error(w, "Could not clear history", 500)
			return
		}
		c.messages = nil
		c.historyBlocked = false
		if c.inbox != nil {
			if err := c.inbox.clear(); err != nil {
				http.Error(w, "Inbox history retained", 500)
				return
			}
		}
		if c.outbox != nil {
			if err := c.outbox.commit(nil); err != nil {
				http.Error(w, "Previous history cleared; outbox history retained", 500)
				return
			}
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/outbox/discard", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(w, r, "POST") {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 2048)
		var b struct {
			Wallet string `json:"wallet"`
			PeerID string `json:"peer_id"`
			ID     string `json:"id"`
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil || !walletPattern.MatchString(b.Wallet) || len(b.ID) != 32 {
			http.Error(w, "Invalid request", 400)
			return
		}
		c := a.get(b.Wallet)
		if c == nil {
			http.Error(w, "Unknown wallet", 404)
			return
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if b.PeerID != c.Cert.PID.String() {
			http.Error(w, errContactPeerChanged.Error(), 409)
			return
		}
		if c.outbox == nil {
			http.Error(w, "Outbox unavailable", 503)
			return
		}
		if err := c.outbox.discard(b.ID); err != nil {
			http.Error(w, err.Error(), 409)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/send", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(w, r, "POST") {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 16384)
		var b struct {
			Wallet string `json:"wallet"`
			Text   string `json:"text"`
			PeerID string `json:"peer_id"`
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil {
			http.Error(w, "Invalid message", 400)
			return
		}
		c := a.get(b.Wallet)
		if c == nil {
			http.Error(w, "Unknown wallet", 404)
			return
		}
		if err := c.send(b.Text, a.own, b.PeerID); err != nil {
			code := 400
			if errors.Is(err, errContactPeerChanged) {
				code = 409
			}
			http.Error(w, err.Error(), code)
			return
		}
		w.WriteHeader(204)
	})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != address || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+address) {
			http.Error(w, "Forbidden", 403)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; form-action 'none'; frame-ancestors 'none'; base-uri 'none'")
		mux.ServeHTTP(w, r)
	})
	return handler, nil
}
