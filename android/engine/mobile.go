package engine

import (
	"encoding/json"
	"errors"
	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/security/noise"
	"github.com/libp2p/go-libp2p/p2p/transport/tcp"
	ma "github.com/multiformats/go-multiaddr"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const origin = "https://appassets.androidplatform.net"
const hostName = "appassets.androidplatform.net"

// Set explicitly at build time using linker -X flags; no private endpoints in source.
var relayAddress = ""
var directoryOrigin = ""

var startMu sync.Mutex
var localHandler http.Handler

// Start initializes once per Android process. All private data stays in app-private storage.
func Start(root string, caPath string, mnemonic string, historyKey string) (string, error) {
	startMu.Lock()
	defer startMu.Unlock()
	if localHandler != nil {
		return renderPage(), nil
	}
	if relayAddress == "" || directoryOrigin == "" {
		return "", errors.New("Chat endpoints are not configured in this build")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	key, raw, err := loadOrCreate(root, mnemonic)
	if err != nil {
		return "", err
	}
	own, err := verified(raw)
	if err != nil {
		return "", err
	}
	pid, err := peer.IDFromPrivateKey(key)
	if err != nil || pid != own.PID {
		return "", errors.New("Local key does not match certificate")
	}
	addr, err := ma.NewMultiaddr(relayAddress)
	if err != nil {
		return "", err
	}
	ri, err := peer.AddrInfoFromP2pAddr(addr)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "contacts")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	history, err := newChatHistory(filepath.Join(root, "history-v05"), chain+"/"+genesis+"/"+own.Identity.Wallet+"/"+own.PID.String(), historyKey)
	if err != nil {
		return "", err
	}
	a := &App{contacts: map[string]*Contact{}, own: own, dir: dir, relay: ri, relayAddr: addr, history: history}
	a.directory, err = newDirectory(directoryOrigin, caPath)
	if err != nil {
		return "", err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	for _, f := range entries {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		raw, e := os.ReadFile(filepath.Join(dir, f.Name()))
		var entry Entry
		if e != nil || json.Unmarshal(raw, &entry) != nil {
			continue
		}
		if e = a.install(entry, false); e != nil {
			log.Println("Skipping contact", e)
		}
	}
	gater, err := newRelayOnlyGater(addr)
	if err != nil {
		return "", err
	}

	h, err := libp2p.New(
		libp2p.Identity(key),
		libp2p.NoListenAddrs,
		libp2p.EnableRelay(),
		libp2p.Transport(tcp.NewTCPTransport),
		libp2p.Security(noise.ID, noise.New),
		libp2p.ConnectionGater(gater),
		libp2p.AddrsFactory(noAdvertisedAddrs),
	)
	if err != nil {
		return "", err
	}
	a.h = h
	h.SetStreamHandler(proto, func(s network.Stream) {
		c := a.byPeer(s.Conn().RemotePeer())
		if c == nil || c.snapshot().PID.String() >= h.ID().String() {
			s.Reset()
			return
		}
		if err := a.handshake(c, s, false); err != nil {
			s.Reset()
			log.Println("Incoming identity rejected:", err)
		}
	})
	localHandler, err = a.handler(hostName)
	if err != nil {
		h.Close()
		return "", err
	}
	go a.reserve()
	go a.loop()
	go a.contactRefreshLoop()
	go a.ownPublicationLoop()
	return renderPage(), nil
}
func renderPage() string {
	r := httptest.NewRequest("GET", origin+"/", nil)
	w := httptest.NewRecorder()
	localHandler.ServeHTTP(w, r)
	return w.Body.String()
}

// Request is exposed only to the bundled WebView. No local server is opened.
func Request(method, path, token, body string) string {
	startMu.Lock()
	handler := localHandler
	startMu.Unlock()
	if handler == nil {
		return response(503, "Engine not ready")
	}
	if len(body) > 16384 {
		return response(413, "Request too large")
	}
	allowed := map[string]string{"/state": "GET", "/contacts": "POST", "/send": "POST", "/directory/publish": "POST", "/directory/auto-publication-policy": "POST", "/directory/add": "POST", "/contacts/manage": "POST", "/contacts/rotation/preview": "POST", "/contacts/rotation/confirm": "POST", "/contacts/rotation/policy": "POST", "/contacts/rotation/archive": "POST", "/outbox/discard": "POST", "/history/clear": "POST"}
	if allowed[path] != method || method == "" {
		return response(403, "Forbidden")
	}
	r := httptest.NewRequest(method, origin+path, strings.NewReader(body))
	r.Header.Set("X-Aurum-Token", token)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return response(w.Code, w.Body.String())
}
func response(status int, body string) string {
	b, _ := json.Marshal(map[string]interface{}{"status": status, "body": body})
	return string(b)
}
