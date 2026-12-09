package main

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

const (
	localRPC  = "127.0.0.1:47657"
	localREST = "127.0.0.1:47691"

	modePreference = "network_mode_testnet2"
)

type localNodeTransport struct {
	transport http.RoundTripper
}

func localRoute(req *http.Request) (string, error) {

	u := req.URL

	if u.Scheme+"://"+u.Host != api ||
		u.User != nil ||
		u.RawPath != "" ||
		u.Fragment != "" ||
		u.Opaque != "" {

		return "", errors.New(
			"Unexpected local node request",
		)
	}

	path := u.Path
	query := u.RawQuery

	if req.Method == http.MethodGet {

		if query == "" &&
			(path == "/status" ||
				path == "/net_info") {

			return localRPC, nil
		}

		const account = "/cosmos/auth/v1beta1/accounts/"

		if query == "" &&
			strings.HasPrefix(path, account) &&
			validSendAddress(
				strings.TrimPrefix(path, account),
			) {

			return localREST, nil
		}

		const balance = "/cosmos/bank/v1beta1/balances/"

		if query == "denom=uaur" &&
			strings.HasPrefix(path, balance) &&
			strings.HasSuffix(path, "/by_denom") {

			address := strings.TrimSuffix(
				strings.TrimPrefix(path, balance),
				"/by_denom",
			)

			if validSendAddress(address) {
				return localREST, nil
			}
		}

		const tx = "/cosmos/tx/v1beta1/txs/"

		if query == "" &&
			strings.HasPrefix(path, tx) &&
			hashPattern.MatchString(
				strings.TrimPrefix(path, tx),
			) {

			return localREST, nil
		}
	}

	if req.Method == http.MethodPost &&
		path == "/cosmos/tx/v1beta1/txs" &&
		query == "" &&
		req.ContentLength > 0 &&
		req.ContentLength <= 16384 &&
		req.Header.Get("Content-Type") == "application/json" {

		return localREST, nil
	}

	return "", errors.New(
		"Endpoint not supported in Full Node mode",
	)
}

func (t *localNodeTransport) RoundTrip(
	req *http.Request,
) (*http.Response, error) {

	if !validNodeIdentity(localNodeID) {
		if localIdentityErr != nil {
			return nil, localIdentityErr
		}
		return nil, errors.New("Local node identity not configured; restart after node setup")
	}
	host, err := localRoute(req)

	if err != nil {
		return nil, err
	}

	clone := req.Clone(req.Context())

	clone.URL.Scheme = "http"
	clone.URL.Host = host
	clone.Host = ""

	return t.transport.RoundTrip(clone)
}

func newLocalClient() *http.Client {

	return &http.Client{
		Timeout: 12 * time.Second,

		Transport: &localNodeTransport{
			transport: &http.Transport{
				Proxy: nil,
			},
		},

		CheckRedirect: func(
			req *http.Request,
			via []*http.Request,
		) error {
			return errors.New("Redirect rejected")
		},
	}
}

func newBackend(mode string) (*http.Client, error) {

	switch mode {

	case "remote":
		return newClient()

	case "local":
		return newLocalClient(), nil

	default:
		return nil, errors.New(
			"Invalid network mode",
		)
	}
}

func expectedBackendNodeID(
	client *http.Client,
) string {

	if client != nil {

		if _, ok := client.Transport.(*localNodeTransport); ok {
			return localNodeID
		}
	}

	return nodeID
}

func backendLabel(client *http.Client) string {

	if expectedBackendNodeID(client) == localNodeID {

		return "Testnet 2 - Local full node synchronized"
	}

	return "Testnet 2 - HTTPS and API node verified"
}

func localUnavailable() fyne.CanvasObject {

	return container.NewVBox(

		heading("Local integration pending", 24),

		widget.NewLabel(
			"This feature is temporarily unavailable in Full Node mode.",
		),

		widget.NewLabel(
			"Select API Mode in Nodes and restart to use it.",
		),

		widget.NewLabel(
			"No automatic remote fallback.",
		),
	)
}

func modePortfolioView(
	mode string,
	w fyne.Window,
	client *http.Client,
	target func() string,
	staking bool,
) fyne.CanvasObject {

	if mode != "remote" && mode != "local" {
		return localUnavailable()
	}

	if staking {
		return newValidatorOverview(w, client, target)
	}
	return newPortfolioView(
		w, client, target, false,
	)
}

func modeStakeActions(
	mode string,
	w fyne.Window,
	client *http.Client,
	target func() string,
) fyne.CanvasObject {

	if mode != "remote" && mode != "local" {
		return localUnavailable()
	}

	return newStakeActions(
		w, client, target,
	)
}

func newNodesView(w fyne.Window, preferences fyne.Preferences, activeMode string, syncPanel fyne.CanvasObject, refreshSync func()) fyne.CanvasObject {
	active := widget.NewLabel("Active backend: " + activeMode)
	mode := widget.NewSelect([]string{"API Mode", "Full Node Mode"}, nil)
	if activeMode == "local" {
		mode.SetSelected("Full Node Mode")
	} else {
		mode.SetSelected("API Mode")
	}
	note := widget.NewLabel("")
	note.Wrapping = fyne.TextWrapWord
	apply := widget.NewButton("Save mode for next restart", func() {
		switch mode.Selected {
		case "API Mode":
			preferences.SetString(modePreference, "remote")
		case "Full Node Mode":
			preferences.SetString(modePreference, "local")
		default:
			return
		}
		note.SetText("Saved. Restart AURUM to apply.")
	})
	return container.NewVScroll(container.NewVBox(syncPanel, widget.NewSeparator(), newNodeControls(w, refreshSync), widget.NewSeparator(), active, mode, apply, note, widget.NewLabel("RPC: "+localRPC), widget.NewLabel("REST: "+localREST), widget.NewLabel("No automatic remote fallback.")))
}

func (t *localNodeTransport) CloseIdleConnections() {

	if transport, ok := t.transport.(interface {
		CloseIdleConnections()
	}); ok {

		transport.CloseIdleConnections()
	}
}
