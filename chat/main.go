package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/crypto"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/protocol/circuitv2/client"
	"github.com/libp2p/go-libp2p/p2p/security/noise"
	"github.com/libp2p/go-libp2p/p2p/transport/tcp"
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
		Expires json.RawMessage `json:"expires_at"`
	} `json:"identity"`
	Raw    []byte    `json:"-"`
	Digest string    `json:"-"`
	Expiry time.Time `json:"-"`
	PID    peer.ID   `json:"-"`
}

// Use the separately tested AURUM Identity Signer as the signature verifier.
// Never invoke signing or open a wallet keyring from this application.
func verified(raw []byte, signer string) (*Cert, error) {
	return verifyCertificate(raw, signer, false)
}

func verifyCertificate(raw []byte, signer string, historical bool) (*Cert, error) {
	if len(raw) == 0 || len(raw) > maxCert {
		return nil, errors.New("Invalid certificate size")
	}
	var c Cert
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, errors.New("Invalid certificate JSON")
	}
	if c.Identity.Network != chain || c.Identity.Genesis != genesis || !walletPattern.MatchString(c.Identity.Wallet) {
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
	if !historical && !time.Now().Before(c.Expiry) {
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
	f, err := os.CreateTemp("", "aurum-cert-*.json")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(raw); err != nil {
		f.Close()
		return nil, err
	}
	if err = f.Close(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	mode, marker := "-verify", "SIGNATURE: VALID"
	if historical {
		mode, marker = "-verify-historical", "HISTORICAL SIGNATURE: VALID"
	}
	out, err := exec.CommandContext(ctx, signer, mode, f.Name()).CombinedOutput()
	if err != nil {
		return nil, errors.New("AURUM certificate verification failed")
	}
	// Check the verifier's output, not just the process exit status.
	lines := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		lines[strings.TrimSpace(line)] = true
	}
	if !lines[marker] || !lines["Wallet: "+c.Identity.Wallet] || !lines["Peer: "+c.Identity.Peer] || !lines["Network: "+chain] {
		return nil, errors.New("Unexpected verifier response")
	}
	return &c, nil
}

type Entry struct {
	Alias        string          `json:"alias"`
	Certificate  json.RawMessage `json:"certificate"`
	Status       string          `json:"status,omitempty"`
	RetiredPeers []string        `json:"retired_peers,omitempty"`
}
type Contact struct {
	autoDeviceChangedPeer string // guarded by mu; transient notification
	deviceChange          *Cert  // last verified replacement, in-memory only
	deviceChangeOldDigest string // guarded by mu
	Entry                 Entry
	Cert                  *Cert
	mu                    sync.Mutex
	stream                network.Stream
	messages              []Message
	dialing               bool
	history               *History
	historyError          bool
	outbox                *Outbox
	outboxError           bool
	flushing              bool
	inbox                 *Inbox
	reliable              bool
	retryAt               time.Time
}

func (c *Contact) add(dir, text string) {
	c.messages = append(c.messages, Message{dir, text, time.Now().Format(time.RFC3339)})
	if len(c.messages) > historyLimit {
		c.messages = append([]Message(nil), c.messages[len(c.messages)-historyLimit:]...)
	}
	if err := c.history.save(c.historyID(), c.messages); err != nil {
		c.historyError = true
		log.Println("Encrypted history save failed; messages retained in RAM")
	} else {
		c.historyError = false
	}
}
func (c *Contact) alive() bool { return time.Now().Before(c.Cert.Expiry) }

// Diagnostic metadata only: never record messages, certificates or keys.
func traceStream(s network.Stream, event string) {
	log.Printf("P2P peer=%s stream=%s event=%s", s.Conn().RemotePeer(), s.ID(), event)
}
func (c *Contact) attach(s network.Stream, scan *bufio.Scanner, own, expected *Cert, reliable bool) error {
	c.mu.Lock()
	if c.Entry.Status == "removed" || c.stream != nil || c.Cert != expected || !c.alive() || !time.Now().Before(own.Expiry) {
		log.Printf("P2P attach refused peer=%s existing=%t changed=%t contact_valid=%t own_valid=%t", s.Conn().RemotePeer(), c.stream != nil, c.Cert != expected, c.alive(), time.Now().Before(own.Expiry))
		c.mu.Unlock()
		s.Reset()
		return errors.New("Contact changed, expired or already connected")
	}
	c.stream = s
	c.reliable = reliable
	c.retryAt = time.Time{}
	c.mu.Unlock()
	traceStream(s, "attached")
	go func() {
		defer func() {
			c.mu.Lock()
			if c.stream == s {
				c.stream = nil
			}
			c.mu.Unlock()
			traceStream(s, "detached")
			s.Close()
		}()
		for scan.Scan() {
			var msg string
			if !reliable && (json.Unmarshal(scan.Bytes(), &msg) != nil || len(msg) > 2000 || strings.TrimSpace(msg) == "") {
				traceStream(s, "invalid_message_frame")
				s.Reset()
				return
			}
			c.mu.Lock()
			if c.Entry.Status == "removed" || c.stream != s || c.Cert != expected || !c.alive() || !time.Now().Before(own.Expiry) {
				log.Printf("P2P read rejected peer=%s replaced=%t cert_changed=%t contact_valid=%t own_valid=%t", s.Conn().RemotePeer(), c.stream != s, c.Cert != expected, c.alive(), time.Now().Before(own.Expiry))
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
		if err := scan.Err(); err != nil {
			log.Printf("P2P peer=%s stream=%s event=read_error error=%v", s.Conn().RemotePeer(), s.ID(), err)
		} else {
			traceStream(s, "read_eof")
		}
	}()
	return nil
}
func (c *Contact) send(text string, own *Cert, expectedPeer string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if expectedPeer == "" || c.Cert == nil || c.Cert.PID.String() != expectedPeer {
		return errors.New("Contact device changed; refresh before sending")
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
	signer, dir      string
	h                host.Host
	relay            *peer.AddrInfo
	relayAddr        ma.Multiaddr
	directory        *Directory
	history          *History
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
	if len(e.Alias) == 0 || len(e.Alias) > 80 {
		return errors.New("Alias must be 1-80 bytes")
	}
	c, err := verifyCertificate(e.Certificate, a.signer, !persist)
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
		samePeer := other.Cert.PID == c.PID || containsPeer(other.Entry.RetiredPeers, c.PID.String()) || containsPeer(e.RetiredPeers, other.Cert.PID.String())
		for _, id := range e.RetiredPeers {
			if containsPeer(other.Entry.RetiredPeers, id) {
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
	storageID := contactStorageID(e, c)
	msgs, err := a.history.load(storageID)
	if err != nil {
		return fmt.Errorf("encrypted history unavailable: %w", err)
	}
	outbox, err := openOutbox(a.history, storageID)
	if err != nil {
		return fmt.Errorf("encrypted history unavailable: outbox: %w", err)
	}
	inbox, err := openInbox(a.history, storageID)
	if err != nil {
		return err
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
	a.contacts[c.Identity.Wallet] = &Contact{Entry: e, Cert: c, history: a.history, messages: msgs, outbox: outbox, inbox: inbox}
	return nil
}

// The Noise connection proves possession of the certified libp2p key.
// The mutual handshake additionally pins the exact signed wallet certificate.
type Hello struct {
	Digest   string `json:"certificate_sha256"`
	Reliable bool   `json:"receipt_v1,omitempty"`
}

func (a *App) handshake(c *Contact, s network.Stream, initiator bool) error {
	log.Printf("P2P peer=%s stream=%s event=handshake_begin initiator=%t", s.Conn().RemotePeer(), s.ID(), initiator)
	c.mu.Lock()
	expected := c.Cert
	removed := c.Entry.Status == "removed"
	c.mu.Unlock()
	if removed {
		return errors.New("Contact removed")
	}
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
			log.Printf("P2P peer=%s stream=%s event=hello_missing error=%v", s.Conn().RemotePeer(), s.ID(), scan.Err())
			return errors.New("Missing identity handshake")
		}
		var hello Hello
		if json.Unmarshal(scan.Bytes(), &hello) != nil {
			traceStream(s, "hello_invalid_json")
			return errors.New("Certificate mismatch")
		}
		if hello.Digest != expected.Digest {
			traceStream(s, "hello_digest_mismatch")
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
	return c.attach(s, scan, a.own, expected, reliable)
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
	c.mu.Lock()
	pid := c.Cert.PID
	removed := c.Entry.Status == "removed"
	c.mu.Unlock()
	defer func() { c.mu.Lock(); c.dialing = false; c.mu.Unlock() }()
	if removed {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := a.h.Connect(ctx, *a.relay); err != nil {
		log.Printf("P2P peer=%s event=relay_connect_failed error=%v", pid, err)
		return
	}
	circuit, err := ma.NewMultiaddr(a.relayAddr.String() + "/p2p-circuit/p2p/" + pid.String())
	if err != nil {
		return
	}
	dest, err := peer.AddrInfoFromP2pAddr(circuit)
	if err != nil {
		return
	}
	ctx = network.WithAllowLimitedConn(ctx, "aurum-chat-v06")
	if err = a.h.Connect(ctx, *dest); err != nil {
		log.Printf("P2P peer=%s event=circuit_connect_failed error=%v", pid, err)
		return
	}
	s, err := a.h.NewStream(ctx, pid, proto)
	if err != nil {
		log.Printf("P2P peer=%s event=new_stream_failed error=%v", pid, err)
		return
	}
	if err = a.handshake(c, s, true); err != nil {
		s.Reset()
		log.Printf("P2P peer=%s stream=%s event=outgoing_handshake_rejected error=%v", pid, s.ID(), err)
	}
}
func (a *App) loop() {
	for {
		for _, c := range a.list() {
			c.mu.Lock()
			if c.Entry.Status == "removed" || !c.alive() || !time.Now().Before(a.own.Expiry) {
				if c.stream != nil {
					traceStream(c.stream, "certificate_expired")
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
			RetiredPeers         []string        `json:"retired_peers,omitempty"`
			Connected            bool            `json:"connected"`
			Expired              bool            `json:"expired"`
			Messages             []Message       `json:"messages"`
			HistoryError         bool            `json:"history_error"`
			Status               string          `json:"status,omitempty"`
			Outbox               []QueuedMessage `json:"outbox"`
			OutboxError          bool            `json:"outbox_error"`
			ReceiptCapable       bool            `json:"receipt_capable"`
		}
		v := make([]View, 0)
		for _, c := range a.list() {
			c.mu.Lock()
			var queued []QueuedMessage
			if c.outbox != nil {
				queued = append([]QueuedMessage(nil), c.outbox.records...)
			}
			v = append(v, View{c.autoDeviceChangedPeer == c.Cert.PID.String(), c.deviceChangePendingLocked(), c.Entry.Alias, c.Cert.Identity.Wallet, c.Cert.PID.String(), append([]string(nil), c.Entry.RetiredPeers...), c.Entry.Status != "removed" && c.stream != nil && c.alive() && time.Now().Before(a.own.Expiry), !c.alive(), c.visibleMessages(), c.historyError, c.Entry.Status, queued, c.outboxError, c.stream != nil && c.reliable})
			c.mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		now := time.Now()
		json.NewEncoder(w).Encode(map[string]interface{}{"wallet": a.own.Identity.Wallet, "expired": !now.Before(a.own.Expiry), "identity_status": identityExpiryStatus(a.own.Expiry, now), "identity_expires_at": a.own.Expiry.Unix(), "contacts": v, "directory": a.directory != nil, "auto_device_rotation": a.autoRotationEnabled(), "auto_own_publication": a.ownPublicationEnabled(), "own_publication_status": a.ownPublicationStatus()})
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
		if b.PeerID == "" || c.Cert == nil || c.Cert.PID.String() != b.PeerID {
			http.Error(w, "Contact device changed; refresh first", 409)
			return
		}
		if c.outbox != nil && c.outbox.unresolved() {
			http.Error(w, "Pending or uncertain outbox messages retained; history clear blocked", 409)
			return
		}
		if e := c.history.save(c.historyID(), []Message{}); e != nil {
			http.Error(w, "Could not clear history", 500)
			return
		}
		c.messages = nil
		c.historyError = false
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
		if b.PeerID == "" || c.Cert == nil || c.Cert.PID.String() != b.PeerID {
			http.Error(w, "Contact device changed; refresh first", 409)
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
			PeerID string `json:"peer_id"`
			Text   string `json:"text"`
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
			http.Error(w, err.Error(), 400)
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

func (a *App) serve(address string) error {
	handler, err := a.handler(address)
	if err != nil {
		return err
	}
	server := &http.Server{Addr: address, Handler: handler, ReadTimeout: 10 * time.Second, WriteTimeout: 45 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	fmt.Println("AURUM CHAT v0.8.0 (Reliable messaging preview): http://" + address)
	return server.ListenAndServe()
}
func main() {
	keyfile := flag.String("key", "peer.key", "Existing libp2p private key")
	generateKey := flag.Bool("generate-peer-key", false, "Create a new peer key at -key and print only its public peer ID")
	protectedOut := flag.String("protect-peer-key-out", "", "Migrate legacy key to a new DPAPI file")
	identity := flag.String("identity", "identity.json", "Own signed certificate")
	signer := flag.String("signer", "", "Absolute path to AURUM Identity Signer")
	dir := flag.String("contacts", "contacts", "Local contact directory")
	web := flag.String("web", "127.0.0.1:18768", "Local web")
	relay := flag.String("relay", "", "Relay address (required for messaging)")
	directoryURL := flag.String("directory", "", "HTTPS identity directory origin")
	directoryCA := flag.String("directory-ca", "", "Trusted directory TLS certificate PEM")
	autoRefresh := flag.Bool("auto-refresh-contacts", false, "Enable experimental periodic certificate refresh")
	exportRecovery := flag.String("export-peer-recovery", "", "Export encrypted peer recovery backup")
	importRecovery := flag.String("import-peer-recovery", "", "Import encrypted peer recovery backup")
	expectedPeer := flag.String("expected-peer", "", "Expected public Peer ID during recovery")

	flag.Parse()

	if *exportRecovery != "" || *importRecovery != "" {
		if *generateKey || *protectedOut != "" || flag.NArg() != 0 {
			log.Fatal("Conflicting recovery arguments")
		}

		if err := runRecoveryCLI(
			*keyfile, *exportRecovery,
			*importRecovery, *expectedPeer,
		); err != nil {
			log.Fatal("Recovery operation failed: ", err)
		}

		return
	}

	if *expectedPeer != "" {
		log.Fatal("-expected-peer requires recovery import")
	}
	if *protectedOut != "" {
		if *generateKey || flag.NArg() != 0 ||
			!filepath.IsAbs(*keyfile) ||
			!filepath.IsAbs(*protectedOut) {
			log.Fatal("Invalid key migration arguments")
		}
	}
	if *generateKey {
		if !filepath.IsAbs(*keyfile) || flag.NArg() != 0 {
			log.Fatal("Key generation requires an absolute -key path and no positional arguments")
		}
		id, err := generatePeerKey(*keyfile)
		if err != nil {
			log.Fatal("Peer key generation failed: ", err)
		}
		fmt.Println("PEER_ID:", id.String())
		return
	}
	must := func(err error) {
		if err != nil {
			log.Fatal(err)
		}
	}
	ip, port, err := net.SplitHostPort(*web)
	must(err)
	if ip != "127.0.0.1" || port == "0" {
		log.Fatal("Web must bind to 127.0.0.1 and a fixed port")
	}
	if *signer == "" || !filepath.IsAbs(*signer) {
		log.Fatal("Specify an absolute -signer path")
	}
	raw, err := os.ReadFile(*identity)
	must(err)
	own, err := verified(raw, *signer)
	must(err)
	raw, err = readPeerKey(*keyfile, *protectedOut != "")
	must(err)
	key, err := crypto.UnmarshalPrivateKey(raw)
	wipePeerBytes(raw)
	must(err)
	pid, err := peer.IDFromPrivateKey(key)
	must(err)
	if pid != own.PID {
		log.Fatal("Local device key does not match the wallet certificate")
	}
	if *protectedOut != "" {
		must(writeProtectedPeerKey(*protectedOut, key))
		fmt.Println("PEER_ID:", pid.String())
		fmt.Println("DPAPI MIGRATION COMPLETE")
		return
	}
	if *relay == "" {
		log.Fatal("Specify -relay with a trusted relay multiaddress")
	}
	addr, err := ma.NewMultiaddr(*relay)
	must(err)
	ri, err := peer.AddrInfoFromP2pAddr(addr)
	must(err)
	must(os.MkdirAll(*dir, 0700))
	history, unlock, err := initWindowsHistory(chain + "\x00" + genesis + "\x00" + own.Identity.Wallet)
	must(err)
	defer unlock()
	a := &App{history: history, contacts: map[string]*Contact{}, own: own, signer: *signer, dir: *dir, relay: ri, relayAddr: addr}
	if *directoryURL != "" || *directoryCA != "" {
		if *directoryURL == "" || *directoryCA == "" {
			log.Fatal("Specify both -directory and -directory-ca")
		}
		a.directory, err = newDirectory(*directoryURL, *directoryCA)
		must(err)
	}
	entries, err := os.ReadDir(*dir)
	must(err)
	for _, f := range entries {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(*dir, f.Name()))
		var e Entry
		if err != nil || json.Unmarshal(raw, &e) != nil {
			log.Println("Skipping unreadable contact", f.Name())
			continue
		}
		var stored Cert
		if json.Unmarshal(e.Certificate, &stored) != nil ||
			!walletPattern.MatchString(stored.Identity.Wallet) ||
			f.Name() != stored.Identity.Wallet+".json" {
			log.Println("Skipping contact with invalid filename or wallet", f.Name())
			continue
		}
		if err := a.install(e, false); err != nil {
			if strings.HasPrefix(err.Error(), "encrypted history unavailable:") {
				must(err)
			}
			log.Println("Skipping contact", f.Name(), err)
		}
	}
	gater, err := newRelayOnlyGater(addr)
	must(err)
	h, err := libp2p.New(libp2p.Identity(key), libp2p.NoListenAddrs, libp2p.EnableRelay(), libp2p.Transport(tcp.NewTCPTransport), libp2p.Security(noise.ID, noise.New), libp2p.ConnectionGater(gater), libp2p.AddrsFactory(noAdvertisedAddrs))
	must(err)
	defer h.Close()
	a.h = h
	h.SetStreamHandler(proto, func(s network.Stream) {
		c := a.byPeer(s.Conn().RemotePeer())
		if c == nil || s.Conn().RemotePeer().String() >= h.ID().String() {
			log.Printf("P2P peer=%s stream=%s event=incoming_refused unknown_contact=%t wrong_dial_order=%t", s.Conn().RemotePeer(), s.ID(), c == nil, s.Conn().RemotePeer().String() >= h.ID().String())
			s.Reset()
			return
		}
		if err := a.handshake(c, s, false); err != nil {
			s.Reset()
			log.Printf("P2P peer=%s stream=%s event=incoming_handshake_rejected error=%v", s.Conn().RemotePeer(), s.ID(), err)
		}
	})
	log.Println("Relay-only connection policy enabled")
	log.Println("Verified local wallet:", own.Identity.Wallet)
	go a.reserve()
	go a.ownPublicationLoop()
	go a.loop()
	if *autoRefresh {
		go a.contactRefreshLoop()
	}
	must(a.serve(*web))
}
