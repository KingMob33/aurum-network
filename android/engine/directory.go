package engine

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

var walletPattern = regexp.MustCompile(`^aur1[qpzry9x8gf2tvdw0s3jn54khce6mua7l]{38}$`)

type Directory struct {
	base   string
	client *http.Client
}

func newDirectory(base, ca string) (*Directory, error) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("Directory must be an HTTPS origin")
	}
	pem, err := os.ReadFile(ca)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		return nil, errors.New("Invalid directory TLS certificate")
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, MaxIdleConns: 4, IdleConnTimeout: 30 * time.Second}
	return &Directory{strings.TrimRight(base, "/"), &http.Client{Transport: transport, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("Directory redirects forbidden") }}}, nil
}
func (d *Directory) request(method, wallet string, raw []byte) ([]byte, error) {
	if !walletPattern.MatchString(wallet) {
		return nil, errors.New("Enter a complete AURUM wallet address")
	}
	req, err := http.NewRequest(method, d.base+"/v1/identities/"+wallet, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if method == http.MethodPut {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := d.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Directory unavailable: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		return nil, errDirectoryNotPublished
	}
	if res.StatusCode != 200 && !(method == http.MethodPut && res.StatusCode == 201) {
		return nil, fmt.Errorf("Directory rejected request (HTTP %d)", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxCert+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxCert {
		return nil, errors.New("Directory response too large")
	}
	return data, nil
}
func (a *App) directoryRoutes(mux *http.ServeMux, authorized func(http.ResponseWriter, *http.Request, string) bool) {
	mux.HandleFunc("/directory/publish", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(w, r, "POST") {
			return
		}
		if a.directory == nil {
			http.Error(w, "Directory not configured", 503)
			return
		}
		if !time.Now().Before(a.own.Expiry) {
			http.Error(w, "Local certificate expired", 400)
			return
		}
		if _, err := a.directory.request(http.MethodPut, a.own.Identity.Wallet, a.own.Raw); err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/directory/add", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(w, r, "POST") {
			return
		}
		if a.directory == nil {
			http.Error(w, "Directory not configured", 503)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 2048)
		var b struct {
			Wallet string `json:"wallet"`
			Alias  string `json:"alias"`
		}
		if json.NewDecoder(r.Body).Decode(&b) != nil {
			http.Error(w, "Invalid request", 400)
			return
		}
		b.Wallet = strings.TrimSpace(b.Wallet)
		if !walletPattern.MatchString(b.Wallet) {
			http.Error(w, "Enter a complete AURUM address", 400)
			return
		}
		if existing := a.get(b.Wallet); existing != nil {
			// Re-adding an existing wallet refreshes only its signed certificate.
			// Its local alias, peer identity and encrypted history stay unchanged.
			if _, err := a.refreshContact(existing); err != nil {
				http.Error(w, err.Error(), 409)
				return
			}
			w.WriteHeader(204)
			return
		}
		if b.Wallet == a.own.Identity.Wallet {
			http.Error(w, "Cannot add your own wallet", 400)
			return
		}
		raw, err := a.directory.request(http.MethodGet, b.Wallet, nil)
		if err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		// Never trust the directory to select the wallet; verify the exact requested address before installation.
		var c Cert
		if json.Unmarshal(raw, &c) != nil || c.Identity.Wallet != b.Wallet {
			http.Error(w, "Directory returned a different wallet", 400)
			return
		}
		if strings.TrimSpace(b.Alias) == "" {
			b.Alias = b.Wallet
		}
		if err = a.install(Entry{Alias: b.Alias, Certificate: raw}, true); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		w.WriteHeader(204)
	})
}
