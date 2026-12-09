package main

import (
	"fmt"
	"fyne.io/fyne/v2/canvas"
	"image/color"
	"net/http"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

func newValidatorOverview(w fyne.Window, client *http.Client, target func() string) fyne.CanvasObject {
	dir, dirErr := walletVaultDir()
	var rows []validatorSummary
	var snap stakingSnapshot
	busy := false
	account := widget.NewLabel("Selected wallet will be shown after Refresh")
	account.Wrapping = fyne.TextWrapWord
	status := widget.NewLabel("Refresh to load validator positions.")
	status.Wrapping = fyne.TextWrapWord
	txStatus := widget.NewLabel("")
	txStatus.Wrapping = fyne.TextWrapWord
	delegated, rewards, unbonding := heading("—", 17), heading("—", 17), heading("—", 17)
	info := widget.NewLabel("")
	info.Wrapping = fyne.TextWrapWord
	detail := widget.NewLabel("Select a validator row for its address and unbonding dates.")
	detail.Wrapping = fyne.TextWrapWord
	headers := []string{"Validator", "Status", "Total stake", "Commission", "My stake", "My rewards", "Unbonding", "Action"}
	var table *widget.Table
	var refresh, check, copyValidator, claimSelected *widget.Button
	selected := ""
	setBusy := func(v bool) {
		busy = v
		if v {
			refresh.Disable()
			check.Disable()
			claimSelected.Disable()
		} else {
			refresh.Enable()
			check.Enable()
		}
		table.Refresh()
	}
	reset := func() {
		rows = nil
		snap = stakingSnapshot{}
		selected = ""
		delegated.Text = "—"
		rewards.Text = "—"
		unbonding.Text = "—"
		delegated.Refresh()
		rewards.Refresh()
		unbonding.Refresh()
		info.SetText("")
		detail.SetText("")
		copyValidator.Disable()
		claimSelected.Disable()
		table.Refresh()
	}
	claim := func(row validatorSummary) {
		if busy || client == nil || dirErr != nil || row.Reward == 0 || !row.Known {
			return
		}
		from := snap.Address
		if target() != from || snap.WithdrawAddress != from || !validStakeIntent("claim", from, row.Address, "", 0) {
			status.SetText("Wallet changed or withdrawal address differs. Refresh before claiming.")
			return
		}
		if _, err := readVault(dir, from); err != nil {
			status.SetText("Select a saved local wallet to claim.")
			return
		}
		password := widget.NewPasswordEntry()
		password.SetPlaceHolder("Wallet password")
		text := fmt.Sprintf("TESTNET 2 ONLY\nWallet: %s\nValidator: %s\n%s\nSnapshot block: %s\nEstimated rewards: %s\nNetwork fee: %s\nEstimated net: %s\nValidator commission: %s (already reflected in rewards)\nActual reward is determined at execution.", from, row.Name, row.Address, snap.Height, formatAUR(row.Reward), formatAUR(sendFee), claimEstimate(row.Reward), row.Commission)
		if row.Reward <= sendFee {
			text += "\nWarning: estimated reward does not exceed the network fee."
		}
		msg := widget.NewLabel(text)
		msg.Wrapping = fyne.TextWrapWord
		feedback := widget.NewLabel("")
		feedback.Wrapping = fyne.TextWrapWord
		var d *dialog.CustomDialog
		confirm := widget.NewButton("Confirm and sign claim", func() {
			if busy || target() != from {
				feedback.SetText("Wallet selection changed or operation in progress.")
				return
			}
			pw := []byte(password.Text)
			if err := validatePassword(pw); err != nil {
				clear(pw)
				feedback.SetText(err.Error())
				return
			}
			setBusy(true)
			password.SetText("")
			d.Hide()
			reset()
			txStatus.SetText("Validating fresh staking state and signing claim...")
			go func() {
				defer clear(pw)
				hash, err := executeStake(client, dir, "claim", from, row.Address, "", 0, pw)
				fyne.Do(func() {
					setBusy(false)
					if err != nil {
						txStatus.SetText("Claim: " + err.Error() + "\n" + hash)
						return
					}
					txStatus.SetText("Claim accepted by node. Not yet confirmed.\nTXID: " + hash + "\nPress Check pending transaction. Do not resend.")
				})
			}()
		})
		confirm.Importance = widget.HighImportance
		d = dialog.NewCustom("Review claim", "Cancel", container.NewVBox(msg, password, feedback, confirm), w)
		d.SetOnClosed(func() { password.SetText("") })
		d.Resize(fyne.NewSize(700, 550))
		d.Show()
	}
	amount := func(n uint64) string { return strings.TrimSuffix(formatAUR(n), " AUR") }
	table = widget.NewTable(func() (int, int) { return len(rows) + 1, len(headers) }, func() fyne.CanvasObject {
		label := widget.NewLabel("")
		button := widget.NewButton("Claim", nil)
		button.Hide()
		return container.NewStack(label, button)
	}, func(id widget.TableCellID, obj fyne.CanvasObject) {
		cell := obj.(*fyne.Container)
		label := cell.Objects[0].(*widget.Label)
		button := cell.Objects[1].(*widget.Button)
		button.Hide()
		button.Disable()
		button.OnTapped = nil
		label.Show()
		label.TextStyle = fyne.TextStyle{}
		if id.Row == 0 {
			label.TextStyle = fyne.TextStyle{Bold: true}
			label.SetText(headers[id.Col])
			return
		}
		if id.Row > len(rows) {
			label.SetText("")
			return
		}
		row := rows[id.Row-1]
		vals := []string{row.Name, row.Status, row.NetworkStake, row.Commission, amount(row.Delegated), amount(row.Reward), amount(row.Unbonding), "—"}
		label.SetText(vals[id.Col])
		if id.Col == 7 && row.Known && row.Reward > 0 && snap.WithdrawAddress == snap.Address {
			label.Hide()
			button.Show()
			button.OnTapped = func() { claim(row) }
			if !busy {
				button.Enable()
			}
		}
	})
	for i, width := range []float32{118, 106, 140, 100, 122, 122, 122, 92} {
		table.SetColumnWidth(i, width)
	}
	table.OnSelected = func(id widget.TableCellID) {
		if id.Row == 0 || id.Row > len(rows) {
			selected = ""
			copyValidator.Disable()
			claimSelected.Disable()
			detail.SetText("")
			return
		}
		r := rows[id.Row-1]
		selected = r.Address
		copyValidator.Enable()
		claimSelected.Disable()
		if !busy && r.Known && r.Reward > 0 && snap.WithdrawAddress == snap.Address {
			claimSelected.Enable()
		}
		lines := []string{r.Name + " | " + r.Address}
		for _, u := range snap.Unbonding {
			if u.Validator == r.Address {
				t, err := time.Parse(time.RFC3339Nano, u.Completion)
				if err == nil {
					n, _ := canonicalNumber(u.Amount)
					lines = append(lines, "Unbonding: "+formatAUR(n)+" | Completion: "+t.Local().Format("2006-01-02 15:04:05"))
				}
			}
		}
		detail.SetText(strings.Join(lines, "\n"))
	}
	copyValidator = widget.NewButton("Copy selected validator address", func() {
		if selected != "" {
			w.Clipboard().SetContent(selected)
		}
	})
	copyValidator.Disable()
	claimSelected = widget.NewButton("Claim selected validator", func() {
		for _, r := range rows {
			if r.Address == selected {
				claim(r)
				return
			}
		}
	})
	claimSelected.Disable()
	refresh = widget.NewButton("Refresh staking", func() {
		if busy {
			return
		}
		reset()
		from := target()
		account.SetText(from)
		if client == nil || !validSendAddress(from) {
			status.SetText("Select a valid wallet in Wallet.")
			return
		}
		setBusy(true)
		status.SetText("Loading a consistent staking snapshot...")
		go func() {
			var s stakingSnapshot
			var result []validatorSummary
			h, err := getHeight(client)
			if err == nil {
				var before uint64
				before, err = canonicalNumber(h)
				if err == nil {
					s, err = stakingSnapshotFor(client, from, before)
					if err == nil {
						result, err = validatorSummaries(s, from, before)
					}
				}
			}
			fyne.Do(func() {
				setBusy(false)
				if target() != from {
					status.SetText("Wallet selection changed. Refresh again.")
					return
				}
				if err != nil {
					status.SetText("Staking unavailable: " + err.Error())
					return
				}
				snap = s
				rows = result
				delegated.Text, _ = displayUnits(s.Delegated)
				rewards.Text, _ = displayRewards(s.RewardsTotal)
				unbonding.Text, _ = displayUnits(s.UnbondingTotal)
				delegated.Refresh()
				rewards.Refresh()
				unbonding.Refresh()
				seconds, _ := canonicalNumber(s.UnbondingSeconds)
				backend := "Remote API"
				if expectedBackendNodeID(client) == localNodeID {
					backend = "Local full node"
				}
				status.SetText(fmt.Sprintf("Block %s | %s | %d validators (including any retired unbonding positions)", s.Height, backend, len(rows)))
				info.SetText(fmt.Sprintf("Unbonding period: %.2f days | Network fee per claim: %s\nWithdraw address: %s", float64(seconds)/86400, formatAUR(sendFee), s.WithdrawAddress))
				table.Refresh()
			})
		}()
	})
	refresh.Importance = widget.HighImportance
	check = widget.NewButton("Check pending transaction", func() {
		if busy || dirErr != nil || client == nil {
			return
		}
		from := target()
		if !validSendAddress(from) {
			txStatus.SetText("Select the wallet used to submit the transaction.")
			return
		}
		setBusy(true)
		txStatus.SetText("Checking transaction for " + from + "...")
		go func() {
			result, err := checkPending(client, dir, from)
			fyne.Do(func() {
				setBusy(false)
				if err != nil {
					txStatus.SetText(err.Error() + "\n" + result)
					return
				}
				reset()
				txStatus.SetText(result + "\nRefresh staking to update rewards.")
			})
		}()
	})
	top := container.NewVBox(heading("Staking - Validators", 24), account, container.NewGridWithColumns(2, refresh, check), status, container.NewGridWithColumns(3, desktopCard("MY STAKE", delegated), desktopCard("REWARDS", rewards), desktopCard("UNBONDING", unbonding)), info, widget.NewLabel("Amounts in AUR | Commission is not the network fee | Scroll table horizontally if needed"))
	bottom := container.NewVBox(container.NewGridWithColumns(2, copyValidator, claimSelected), detail, txStatus)
	minimum := canvas.NewRectangle(color.Transparent)
	minimum.SetMinSize(fyne.NewSize(240, 218))
	return container.NewVScroll(container.NewBorder(top, bottom, nil, nil, container.NewStack(minimum, table)))
}
