package main

import (
	"context"
	"errors"
	"fmt"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
	"image/color"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type historyTableRow struct {
	hash, height, date string
	code               uint32
	credit, debit, fee uint64
}

func historyTableMatches(r historyTableRow, filter, query string) bool {
	if !strings.Contains(r.hash, strings.ToUpper(strings.TrimSpace(query))) {
		return false
	}
	switch filter {
	case "Incoming":
		return r.code == 0 && r.credit > 0
	case "Outgoing":
		return r.code == 0 && r.debit > 0
	case "Failed":
		return r.code != 0
	default:
		return true
	}
}
func validateHistoryTable(h historySnapshot, address string, before uint64) ([]historyTableRow, error) {
	height, e := verifySnapshot(h.snapshotHeader, address, before)
	if e != nil || h.Rows == nil || h.Limited == nil || len(h.Rows) > 20 {
		return nil, errors.New("Invalid history snapshot")
	}
	rows := make([]historyTableRow, 0, len(h.Rows))
	seen := map[string]bool{}
	for _, r := range h.Rows {
		n, e := canonicalNumber(r.Height)
		if e != nil || n == 0 || n > height || r.Code == nil || !hashPattern.MatchString(r.Hash) || seen[r.Hash] {
			return nil, errors.New("Invalid history row")
		}
		seen[r.Hash] = true
		credit, e := localUnits(r.Received)
		if e != nil {
			return nil, e
		}
		debit, e := localUnits(r.Sent)
		if e != nil {
			return nil, e
		}
		fee, e := localUnits(r.Fee)
		if e != nil {
			return nil, e
		}
		row := historyTableRow{hash: r.Hash, height: r.Height, code: *r.Code, credit: credit, debit: debit, fee: fee, date: "—"}
		if t, e := time.Parse(time.RFC3339Nano, r.Time); e == nil {
			row.date = t.Local().Format("06-01-02 15:04:05")
		}
		rows = append(rows, row)
	}
	return rows, nil
}
func readHistoryTable(client *http.Client, address string) ([]historyTableRow, string, error) {
	if client == nil || !validSendAddress(address) {
		return nil, "", errors.New("Select a valid wallet")
	}
	height, e := getHeight(client)
	if e != nil {
		return nil, "", e
	}
	before, e := canonicalNumber(height)
	if e != nil {
		return nil, "", e
	}
	h, e := historySnapshotFor(client, address, before)
	if e != nil {
		return nil, "", e
	}
	rows, e := validateHistoryTable(h, address, before)
	if e != nil {
		return nil, "", e
	}
	c, local := localPortfolioClient(client)
	if local {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cache := map[string]string{}
		budget := 8
		for i := range rows {
			if rows[i].date != "—" {
				continue
			}
			bh := rows[i].height
			if v, ok := cache[bh]; ok {
				rows[i].date = v
				continue
			}
			if budget == 0 || ctx.Err() != nil {
				continue
			}
			budget--
			var b struct {
				Result struct {
					Block struct {
						Header struct {
							Chain  string    `json:"chain_id"`
							Height string    `json:"height"`
							Time   time.Time `json:"time"`
						} `json:"header"`
					} `json:"block"`
				} `json:"result"`
			}
			q := url.Values{"height": {bh}}
			v := "—"
			if e := localReadJSON(ctx, c, localRPC, "/block?"+q.Encode(), "", &b); e == nil {
				head := b.Result.Block.Header
				if head.Chain == chain && head.Height == bh && !head.Time.IsZero() {
					v = head.Time.Local().Format("06-01-02 15:04:05")
				}
			}
			cache[bh] = v
			rows[i].date = v
		}
	}
	if _, e = getHeight(client); e != nil {
		return nil, "", e
	}
	status := fmt.Sprintf("Block %s | %d recent indexed transactions", h.Height, len(rows))
	if *h.Limited {
		status += " | Index window limited"
	}
	if local {
		status += " | Local node"
	} else {
		status += " | API"
	}
	return rows, status, nil
}
func newHistoryTable(w fyne.Window, client *http.Client, target func() string) (fyne.CanvasObject, func()) {
	account := widget.NewLabel("")
	account.Wrapping = fyne.TextWrapWord
	status := widget.NewLabel("Refresh to load recent indexed transactions.")
	status.Wrapping = fyne.TextWrapWord
	search := widget.NewEntry()
	search.SetPlaceHolder("Search TXID")
	filter := widget.NewSelect([]string{"All", "Incoming", "Outgoing", "Failed"}, nil)
	filter.SetSelected("All")
	details := widget.NewLabel("Select a transaction to see its full TXID.")
	details.Wrapping = fyne.TextWrapWord
	var all, visible []historyTableRow
	selected := ""
	loadedAccount := ""
	epoch := uint64(0)
	busy := false
	_, local := localPortfolioClient(client)
	debitHeader := "Sent AUR"
	feeHeader := "Fee AUR"
	hint := "API history: sent and fee are reported separately by the API."
	if local {
		debitHeader = "Debits incl. fee"
		feeHeader = "Fee (included)"
		hint = "Local liquid debits include network fees. Do not subtract the fee again."
	}
	headers := []string{"Date / local", "Block", "Result", "Credits AUR", debitHeader, feeHeader, "TXID"}
	var table *widget.Table
	copyButton := widget.NewButton("Copy full TXID", func() {
		if loadedAccount == target() && hashPattern.MatchString(selected) {
			w.Clipboard().SetContent(selected)
		}
	})
	copyButton.Disable()
	resetSelection := func() {
		selected = ""
		details.SetText("Select a transaction to see its full TXID.")
		copyButton.Disable()
	}
	table = widget.NewTable(func() (int, int) { return len(visible) + 1, len(headers) }, func() fyne.CanvasObject { return widget.NewLabel("") }, func(id widget.TableCellID, obj fyne.CanvasObject) {
		label := obj.(*widget.Label)
		if id.Row == 0 {
			label.TextStyle = fyne.TextStyle{Bold: true}
			label.SetText(headers[id.Col])
			return
		}
		label.TextStyle = fyne.TextStyle{}
		if id.Row < 1 || id.Row > len(visible) {
			label.SetText("")
			return
		}
		r := visible[id.Row-1]
		result := "Confirmed"
		if r.code != 0 {
			result = fmt.Sprintf("Failed (%d)", r.code)
		}
		amount := func(n uint64) string { return strings.TrimSuffix(formatAUR(n), " AUR") }
		values := []string{r.date, r.height, result, amount(r.credit), amount(r.debit), amount(r.fee), r.hash[:12] + "…"}
		label.SetText(values[id.Col])
	})
	for i, width := range []float32{147, 74, 100, 122, 134, 124, 122} {
		table.SetColumnWidth(i, width)
	}
	table.OnSelected = func(id widget.TableCellID) {
		resetSelection()
		if id.Row < 1 || id.Row > len(visible) || loadedAccount != target() {
			return
		}
		r := visible[id.Row-1]
		selected = r.hash
		details.SetText("TXID: " + selected)
		copyButton.Enable()
	}
	render := func() {
		resetSelection()
		table.UnselectAll()
		visible = nil
		for _, r := range all {
			if historyTableMatches(r, filter.Selected, search.Text) {
				visible = append(visible, r)
			}
		}
		table.Refresh()
	}
	filter.OnChanged = func(string) { render() }
	search.OnChanged = func(string) { render() }
	reset := func() {
		epoch++
		all = nil
		loadedAccount = ""
		account.SetText(target())
		status.SetText("Wallet changed. Refresh history.")
		render()
	}
	var refresh *widget.Button
	refresh = widget.NewButton("Refresh history", func() {
		if busy {
			return
		}
		reset()
		a := target()
		if !validSendAddress(a) {
			status.SetText("Select a valid wallet")
			return
		}
		busy = true
		refresh.Disable()
		n := epoch
		status.SetText("Reading selected backend...")
		go func() {
			rows, note, e := readHistoryTable(client, a)
			fyne.Do(func() {
				busy = false
				refresh.Enable()
				if n != epoch || a != target() {
					return
				}
				if e != nil {
					status.SetText("History unavailable: " + e.Error())
					return
				}
				all = rows
				loadedAccount = a
				status.SetText(note)
				render()
			})
		}()
	})
	refresh.Importance = widget.HighImportance
	explanation := widget.NewLabel(hint + " Recent index only (max 20). Missing dates are shown as —.")
	explanation.Wrapping = fyne.TextWrapWord
	minimum := canvas.NewRectangle(color.Transparent)
	minimum.SetMinSize(fyne.NewSize(240, 260))
	top := container.NewVBox(heading("Transaction history", 22), account, container.NewBorder(nil, nil, filter, refresh, search), status, explanation)
	bottom := container.NewVBox(details, copyButton)
	return container.NewBorder(top, bottom, nil, nil, container.NewStack(minimum, table)), reset
}
