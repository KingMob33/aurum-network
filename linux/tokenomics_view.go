package main

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

func newTokenomicsView(client *http.Client, mode string) fyne.CanvasObject {
	status := widget.NewLabel("Refresh to read the local blockchain.")
	status.Wrapping = fyne.TextWrapWord
	captions := []string{"GENESIS SUPPLY", "CURRENT SUPPLY", "NET SUPPLY REDUCTION", "MINT INFLATION", "BONDED STAKE", "COMMUNITY POOL", "CONSENSUS VALIDATORS", "FEE BURN (DESIGN TARGET)"}
	values := make([]*canvas.Text, len(captions))
	cards := make([]fyne.CanvasObject, len(captions))
	for i, caption := range captions {
		values[i] = heading("—", 17)
		cards[i] = desktopCard(caption, values[i])
	}
	values[7].Text = "25% (target)"
	share := widget.NewLabel("Bonded share: —")
	share.Wrapping = fyne.TextWrapWord
	strip, setAllocation := newDesktopAllocation()
	details := container.NewVBox()
	tax := widget.NewLabel("Community tax: —")
	tax.Wrapping = fyne.TextWrapWord
	warning := widget.NewLabel("Net supply reduction is not a cumulative fee-burn counter. Not bonded does not equal circulating supply. Consensus addresses do not prove independent operators.")
	warning.Wrapping = fyne.TextWrapWord
	clearView := func() {
		for i, v := range values {
			if i == 7 {
				continue
			}
			v.Text = "—"
			v.Refresh()
		}
		share.SetText("Bonded share: —")
		tax.SetText("Community tax: —")
		setAllocation([3]uint64{})
		details.Objects = nil
		details.Refresh()
	}
	var refresh *widget.Button
	refresh = widget.NewButton("Refresh tokenomics", func() {
		if refresh.Disabled() {
			return
		}
		refresh.Disable()
		clearView()
		status.SetText("Reading a common-height local snapshot...")
		go func() {
			s, err := readEconomics(client)
			fyne.Do(func() {
				refresh.Enable()
				if err != nil {
					status.SetText("Tokenomics unavailable: " + err.Error())
					return
				}
				vals := []string{formatAUR(s.Genesis), formatAUR(s.Supply), economicsReduction(s.Genesis, s.Supply), s.Inflation, formatAUR(s.Bonded), s.Community, fmt.Sprint(len(s.Powers))}
				for i, v := range vals {
					values[i].Text = v
					values[i].Refresh()
				}
				share.SetText("Bonded share: " + economicsPercent(s.Bonded, s.Supply) + " | Not bonded pool: " + formatAUR(s.NotBonded))
				setAllocation([3]uint64{s.Bonded, 0, s.Supply - s.Bonded})
				tax.SetText("Community tax: " + s.Tax)
				for _, v := range s.Powers {
					label := widget.NewLabel(v.Address + "\nVoting power: " + fmt.Sprint(v.Power) + " | " + economicsPercent(v.Power, s.TotalPower))
					label.Wrapping = fyne.TextWrapWord
					bar := widget.NewProgressBar()
					bar.TextFormatter = func() string { return "" }
					bar.SetValue(float64(v.Power) / float64(s.TotalPower))
					details.Add(container.NewVBox(label, bar))
				}
				note := "Local snapshot | Block " + s.Height + " | " + time.Now().Format("15:04:05")
				if len(s.Warnings) > 0 {
					note += " | " + strings.Join(s.Warnings, "; ")
				}
				status.SetText(note)
			})
		}()
	})
	refresh.Importance = widget.HighImportance
	if mode != "local" {
		refresh.Disable()
		status.SetText("Tokenomics requires Full Node Mode. Change mode in Nodes and restart. No remote fallback.")
	}
	legend := widget.NewLabel("Gold: bonded | Blue: remaining supply")
	legend.Wrapping = fyne.TextWrapWord
	return container.NewVScroll(container.NewVBox(heading("Network economics", 22), refresh, status, container.NewGridWithColumns(2, cards...), share, strip, legend, tax, widget.NewSeparator(), heading("Consensus voting power", 18), details, widget.NewSeparator(), warning))
}
