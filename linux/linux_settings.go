package main

import (
	"os"
	"path/filepath"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

const dashboardRefreshPreference = "dashboard_refresh_testnet2"

func dashboardInterval(value string) time.Duration {
	switch value {
	case "30":
		return 30 * time.Second
	case "60":
		return time.Minute
	default:
		return 0
	}
}

func newLinuxSettings(p fyne.Preferences, activeMode string) fyne.CanvasObject {
	feedback := widget.NewLabel("")
	feedback.Wrapping = fyne.TextWrapWord
	active := widget.NewLabel("Active blockchain backend: " + activeMode)
	active.Wrapping = fyne.TextWrapWord
	interval := widget.NewSelect([]string{"Manual only", "Every 30 seconds", "Every 60 seconds"}, nil)
	switch dashboardInterval(p.StringWithFallback(dashboardRefreshPreference, "0")) {
	case 30 * time.Second:
		interval.SetSelected("Every 30 seconds")
	case time.Minute:
		interval.SetSelected("Every 60 seconds")
	default:
		interval.SetSelected("Manual only")
	}
	save := widget.NewButton("Save dashboard preferences", func() {
		switch interval.Selected {
		case "Manual only":
			p.SetString(dashboardRefreshPreference, "0")
		case "Every 30 seconds":
			p.SetString(dashboardRefreshPreference, "30")
		case "Every 60 seconds":
			p.SetString(dashboardRefreshPreference, "60")
		default:
			return
		}
		feedback.SetText("Saved. Restart AURUM to apply dashboard refresh settings.")
	})
	save.Importance = widget.HighImportance
	dir, err := walletVaultDir()
	if err != nil {
		dir = "Unavailable"
	}
	home, err := os.UserHomeDir()
	node := "Unavailable"
	if err == nil {
		node = filepath.Join(home, ".aurum-linux-testnet-2")
	}
	wrap := func(s string) *widget.Label { l := widget.NewLabel(s); l.Wrapping = fyne.TextWrapWord; return l }
	return container.NewVScroll(container.NewVBox(
		heading("Settings", 24),
		heading("Wallet", 18),
		wrap("Dashboard auto-refresh runs only on the Wallet tab. Manual refresh is always available."),
		interval, save, feedback,
		widget.NewSeparator(),
		heading("Network", 18), active,
		wrap("Change API / Full Node mode in Nodes. Restart required. No automatic fallback."),
		wrap("Chain: "+chain),
		wrap("Remote HTTPS API: "+api),
		wrap("Local RPC: "+localRPC+" | Local REST: "+localREST),
		wrap("Local service: "+managedNodeUnit),
		widget.NewSeparator(),
		heading("Protocol", 18),
		wrap("Maximum supply: 1,000,000 AUR | Precision: 8 decimals"),
		wrap("Transfer and staking operation fee: "+formatAUR(sendFee)),
		wrap("Transaction fee burn: 25% | Validator commission varies by validator"),
		widget.NewSeparator(),
		heading("Local data", 18),
		wrap("Wallet vault: "+dir), wrap("Full node: "+node),
		wrap("Keys and signing remain local. Chat uses its separate relay and directory."),
		wrap("Testnet development build LIN-015B. Not for real funds."),
	))
}
