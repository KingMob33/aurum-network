package main

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

const (
	chain  = "aurum-testnet-2"
	api    = "https://144.24.241.73:18118"
	nodeID = "f234bbffe4b3eeb6b5d4b97d974877301357b82b"
	caHash = "2a2f8414b80a447ae94c2deae35734a6dd5e87e8053768527155c07deaadd6a9"
)

//go:embed assets/directory-ca.crt
var caPEM []byte

var gold = color.NRGBA{R: 220, G: 188, B: 113, A: 255}
var black = color.NRGBA{R: 18, G: 20, B: 24, A: 255}
var panel = color.NRGBA{R: 29, G: 32, B: 38, A: 255}

type aurumTheme struct {
	fyne.Theme
}

func (t aurumTheme) Color(
	name fyne.ThemeColorName,
	variant fyne.ThemeVariant,
) color.Color {

	switch name {
	case theme.ColorNameBackground:
		return black
	case theme.ColorNameInputBackground:
		return panel
	case theme.ColorNamePrimary:
		return gold
	case theme.ColorNameForeground:
		return color.NRGBA{R: 235, G: 235, B: 237, A: 255}
	case fyne.ThemeColorName("foregroundOnPrimary"):
		return color.NRGBA{R: 25, G: 22, B: 16, A: 255}
	}

	return t.Theme.Color(name, theme.VariantDark)
}

func newClient() (*http.Client, error) {

	if fmt.Sprintf("%x", sha256.Sum256(caPEM)) != caHash {
		return nil, errors.New("CA integrity failure")
	}

	roots := x509.NewCertPool()

	if !roots.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("Invalid public CA")
	}

	return &http.Client{
		Timeout: 12 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: &tls.Config{
				RootCAs:    roots,
				MinVersion: tls.VersionTLS12,
			},
		},
		CheckRedirect: func(
			req *http.Request,
			via []*http.Request,
		) error {
			return errors.New("Redirect rejected")
		},
	}, nil
}

func getJSON(
	client *http.Client,
	path string,
	target any,
) error {

	response, err := client.Get(api + path)

	if err != nil {
		return err
	}

	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", response.StatusCode)
	}

	const limit = 1024 * 1024

	data, err := io.ReadAll(
		io.LimitReader(response.Body, limit+1),
	)

	if err != nil {
		return err
	}

	if len(data) > limit {
		return errors.New("Response too large")
	}

	return json.Unmarshal(data, target)
}

type statusResponse struct {
	Result struct {
		NodeInfo struct {
			Network string `json:"network"`
			ID      string `json:"id"`
		} `json:"node_info"`

		SyncInfo struct {
			Height     string    `json:"latest_block_height"`
			BlockTime  time.Time `json:"latest_block_time"`
			CatchingUp bool      `json:"catching_up"`
		} `json:"sync_info"`

		ValidatorInfo struct {
			VotingPower string `json:"voting_power"`
		} `json:"validator_info"`
	} `json:"result"`
}

func getHeight(client *http.Client) (string, error) {

	var status statusResponse

	if err := getJSON(client, "/status", &status); err != nil {
		return "", err
	}

	r := status.Result

	if r.NodeInfo.Network != chain ||
		!validNodeIdentity(expectedBackendNodeID(client)) ||
		r.NodeInfo.ID != expectedBackendNodeID(client) ||
		r.ValidatorInfo.VotingPower != "0" ||
		r.SyncInfo.CatchingUp {

		return "", errors.New("Unexpected network or API node")
	}

	age := time.Since(r.SyncInfo.BlockTime)

	if age > 60*time.Second || age < -15*time.Second {
		return "", errors.New("Stale or invalid block timestamp")
	}

	h, err := strconv.ParseUint(r.SyncInfo.Height, 10, 64)

	if err != nil || h == 0 {
		return "", errors.New("Invalid block height")
	}

	return r.SyncInfo.Height, nil
}

var addressPattern = regexp.MustCompile(
	`^aur1[qpzry9x8gf2tvdw0s3jn54khce6mua7l]{38}$`,
)

func formatAUR(units uint64) string {
	return fmt.Sprintf(
		"%d.%08d AUR",
		units/100000000,
		units%100000000,
	)
}

func getBalance(
	client *http.Client,
	address string,
) (string, error) {

	if !addressPattern.MatchString(address) {
		return "", errors.New("Invalid wallet address format")
	}

	var result struct {
		Balance struct {
			Denom  string `json:"denom"`
			Amount string `json:"amount"`
		} `json:"balance"`
	}

	path := "/cosmos/bank/v1beta1/balances/" +
		address + "/by_denom?denom=uaur"

	if err := getJSON(client, path, &result); err != nil {
		return "", err
	}

	if result.Balance.Denom != "uaur" {
		return "", errors.New("Unexpected denomination")
	}

	units, err := strconv.ParseUint(
		result.Balance.Amount, 10, 64,
	)

	if err != nil || units > 100000000000000 {
		return "", errors.New("Invalid balance")
	}

	return formatAUR(units), nil
}

func heading(text string, size float32) *canvas.Text {

	label := canvas.NewText(text, gold)
	label.TextSize = size
	label.TextStyle = fyne.TextStyle{Bold: true}

	return label
}

func main() {
	localNodeID, localIdentityErr = readLocalNodeIdentity()

	a := app.NewWithID("org.aurum.linux.testnet2")

	a.Settings().SetTheme(
		aurumTheme{Theme: theme.DarkTheme()},
	)

	w := a.NewWindow(
		"AURUM Linux - Testnet 2",
	)

	w.Resize(fyne.NewSize(1080, 720))

	mode := a.Preferences().StringWithFallback(
		modePreference, "remote",
	)

	client, clientErr := newBackend(mode)

	balance := heading("— AUR", 25)
	total := heading("—", 25)
	delegated := heading("—", 19)
	unbonding := heading("—", 19)
	reward := heading("—", 19)
	strip, setAllocation := newDesktopAllocation()
	portfolioNote := widget.NewLabel("Total excludes rewards. Full portfolio available in Full Node mode.")
	portfolioNote.Wrapping = fyne.TextWrapWord
	clearAssets := func() {
		for _, v := range []*canvas.Text{total, delegated, unbonding, reward} {
			v.Text = "—"
			v.Refresh()
		}
		setAllocation([3]uint64{})
		portfolioNote.SetText("Total excludes rewards. Full portfolio requires a common-height local snapshot.")
	}
	var navigate func(string)

	height := widget.NewLabel("--")

	status := widget.NewLabel(
		"Network not checked",
	)

	status.Wrapping = fyne.TextWrapWord

	address := widget.NewEntry()
	address.SetPlaceHolder("aur1... public wallet address")

	address.OnChanged = func(string) {
		clearAssets()
		balance.Text = "-- AUR"
		balance.Refresh()
		height.SetText("--")
		status.SetText("Address changed - refresh balance")
	}

	var refresh *widget.Button

	refresh = widget.NewButton(
		"Refresh network and balance",
		func() {

			target := address.Text
			clearAssets()

			refresh.Disable()
			address.Disable()

			balance.Text = "-- AUR"
			balance.Refresh()

			height.SetText("--")
			status.SetText("Connecting to Testnet 2...")

			go func() {

				var h, b string
				err := clientErr
				var balanceErr error
				var assets desktopAssets
				var assetsErr error

				if err == nil {
					h, err = getHeight(client)
				}

				if err == nil && target != "" {
					b, balanceErr = getBalance(client, target)
					if balanceErr == nil && mode == "local" {
						assets, assetsErr = readDesktopAssets(client, target)
						if assetsErr == nil {
							h = assets.Height
							b = formatAUR(assets.Liquid)
						}
					}
				}

				fyne.Do(func() {

					refresh.Enable()
					address.Enable()

					if target != address.Text {
						status.SetText("Address changed - refresh balance")
						return
					}

					if err != nil {
						status.SetText(
							"Network verification failed: " +
								err.Error(),
						)
						return
					}

					height.SetText(h)

					if balanceErr != nil {

						status.SetText(
							"Network verified. Balance unavailable: " +
								balanceErr.Error(),
						)

						return
					}

					status.SetText(
						backendLabel(client),
					)

					if b != "" {
						balance.Text = b
						balance.Refresh()
					}
					if mode == "local" && target != "" {
						if assetsErr != nil {
							portfolioNote.SetText("Portfolio unavailable: " + assetsErr.Error() + ". Only the separate liquid balance is shown.")
						} else if assets.Height != "" {
							total.Text = formatAUR(assets.Total)
							delegated.Text = formatAUR(assets.Delegated)
							unbonding.Text = formatAUR(assets.Unbonding)
							reward.Text = formatAUR(assets.Reward)
							for _, v := range []*canvas.Text{total, delegated, unbonding, reward} {
								v.Refresh()
							}
							setAllocation([3]uint64{assets.Liquid, assets.Delegated, assets.Unbonding})
							portfolioNote.SetText("Common-height snapshot: block " + assets.Height + " | Total excludes rewards.")
						}
					} else if mode == "remote" {
						portfolioNote.SetText("API mode: liquid balance only here. Open Staking for positions and rewards.")
					}

				})
			}()
		},
	)

	refresh.Importance = widget.HighImportance

	copyFeedback := widget.NewLabel("")
	copyAddress := widget.NewButton("Copy address", func() {
		if validSendAddress(address.Text) {
			w.Clipboard().SetContent(address.Text)
			copyFeedback.SetText("Public address copied")
		} else {
			copyFeedback.SetText("No valid address selected")
		}
	})

	shortcut := func(label, page string) *widget.Button {
		return widget.NewButton(label, func() {
			if navigate != nil {
				navigate(page)
			}
		})
	}
	dashboard := container.NewVBox(
		container.NewGridWithColumns(2, desktopCard("TOTAL (EXCL. REWARDS)", total), desktopCard("AVAILABLE / AUR", balance)),
		container.NewGridWithColumns(3, desktopCard("DELEGATED", delegated), desktopCard("UNBONDING", unbonding), desktopCard("REWARDS", reward)),
		strip,
		widget.NewLabel("Gold: available  •  Green: delegated  •  Blue: unbonding"),
		portfolioNote,
		container.NewGridWithColumns(2, shortcut("Send", "Send"), shortcut("Receive / QR", "Receive"), shortcut("Staking", "Staking"), shortcut("Chat P2P", "Chat")),
		widget.NewSeparator(),
		widget.NewLabel("Public wallet address"), address,
		container.NewGridWithColumns(2, copyAddress, shortcut("Manage accounts", "Accounts")), copyFeedback,
		container.NewGridWithColumns(2, desktopCard("NETWORK", widget.NewLabel(chain)), desktopCard("BLOCK HEIGHT", height)),
		refresh, status,
	)

	syncPanel, refreshSync := newSyncProgress()
	historyView, resetHistory := newHistoryTable(w, client, func() string { return address.Text })
	oldAddressChanged := address.OnChanged
	address.OnChanged = func(v string) { oldAddressChanged(v); resetHistory() }
	pages := []*container.TabItem{

		container.NewTabItem("Wallet", container.NewVScroll(dashboard)),

		container.NewTabItem(
			"Receive",
			newReceiveView(w),
		),

		container.NewTabItem(
			"Send",
			newSendView(w, client, clientErr),
		),

		container.NewTabItem(
			"Accounts",
			newWalletManager(w, func(target string) error {
				if address.Disabled() {
					return errors.New("Wait for network refresh")
				}
				address.SetText(target)
				balance.Text = "-- AUR"
				balance.Refresh()
				height.SetText("--")

				a.Preferences().SetString(
					"selected_wallet_testnet2",
					target,
				)
				copyFeedback.SetText("")
				refresh.OnTapped()

				return nil
			}),
		),

		container.NewTabItem(
			"Staking", container.NewAppTabs(
				container.NewTabItem(
					"Overview",
					modePortfolioView(mode,
						w, client,
						func() string { return address.Text },
						true,
					),
				),
				container.NewTabItem(
					"Operations",
					modeStakeActions(mode,
						w, client,
						func() string { return address.Text },
					),
				),
			),
		),

		container.NewTabItem("Tokenomics", newTokenomicsView(client, mode)),
		container.NewTabItem(
			"Chat", newLinuxChat(w, func() string { return address.Text }),
		),

		container.NewTabItem(
			"History", historyView,
		),

		container.NewTabItem(
			"Nodes", newNodesView(w, a.Preferences(), mode, syncPanel, refreshSync),
		),

		container.NewTabItem(
			"Settings", newLinuxSettings(a.Preferences(), mode),
		),
	}
	shell, selectedPage, selectPage := newDesktopShell(pages, mode)
	navigate = selectPage
	// Poll public reference only while Nodes is selected; no wallet data sent.
	syncDone := make(chan struct{})
	w.SetOnClosed(func() { close(syncDone) })
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-syncDone:
				return
			case <-ticker.C:
				fyne.Do(func() {
					select {
					case <-syncDone:
						return
					default:
					}
					if selectedPage() == "Nodes" {
						refreshSync()
					}
				})
			}
		}
	}()
	w.SetContent(shell)

	// Restore the last selected local wallet.
	// Only the public address is stored in preferences.
	dir, dirErr := walletVaultDir()

	startupWallet := ""

	if dirErr == nil {
		wallets, err := listWallets(dir)

		if err == nil {

			preferred := a.Preferences().String(
				"selected_wallet_testnet2",
			)

			for _, v := range wallets {
				if !validSendAddress(v.Address) {
					continue
				}

				if startupWallet == "" {
					startupWallet = v.Address
				}

				if v.Address == preferred {
					startupWallet = v.Address
					break
				}
			}

		} else {
			status.SetText("Wallet storage review required")
		}
	} else {
		status.SetText("Wallet storage unavailable")
	}

	if startupWallet != "" {

		address.SetText(startupWallet)

		a.Preferences().SetString(
			"selected_wallet_testnet2",
			startupWallet,
		)
	}

	w.Show()

	if startupWallet != "" {
		refresh.OnTapped()
	}

	if interval := dashboardInterval(a.Preferences().StringWithFallback(dashboardRefreshPreference, "0")); interval > 0 {
		done := make(chan struct{})
		w.SetOnClosed(func() { close(done); close(syncDone) })
		go func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-done:
					return
				case <-ticker.C:
					fyne.Do(func() {
						select {
						case <-done:
							return
						default:
						}
						if selectedPage() == "Wallet" && !refresh.Disabled() && !address.Disabled() && validSendAddress(address.Text) {
							refresh.OnTapped()
						}
					})
				}
			}
		}()
	}
	a.Run()

}
