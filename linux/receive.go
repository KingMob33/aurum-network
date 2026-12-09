package main

import (
	"errors"
	"image"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	qrcode "github.com/skip2/go-qrcode"
)

func walletQRCode(address string) (image.Image, error) {

	if !validSendAddress(address) {
		return nil, errors.New("Invalid wallet address")
	}

	q, err := qrcode.New(address, qrcode.Medium)

	if err != nil {
		return nil, err
	}

	return q.Image(320), nil
}

func newReceiveView(w fyne.Window) fyne.CanvasObject {

	dir, dirErr := walletVaultDir()

	known := map[string]string{}

	selected := ""

	selector := widget.NewSelect(nil, nil)
	selector.PlaceHolder = "Select receiving wallet"

	address := widget.NewLabel("")

	address.Wrapping = fyne.TextWrapWord

	state := widget.NewLabel("Select a saved wallet")
	state.Wrapping = fyne.TextWrapWord

	qr := canvas.NewImageFromImage(
		image.NewRGBA(image.Rect(0, 0, 320, 320)),
	)

	qr.FillMode = canvas.ImageFillContain
	qr.SetMinSize(fyne.NewSize(280, 280))
	qr.Hide()

	copyButton := widget.NewButton(
		"Copy wallet address",
		func() {

			if !validSendAddress(selected) {
				return
			}

			w.Clipboard().SetContent(selected)

			state.SetText(
				"Public wallet address copied",
			)
		},
	)

	copyButton.Importance = widget.HighImportance
	copyButton.Disable()

	selector.OnChanged = func(label string) {

		selected = ""
		address.SetText("")
		qr.Hide()
		copyButton.Disable()

		target := known[label]

		if !validSendAddress(target) {
			state.SetText("Select a saved wallet")
			return
		}

		img, err := walletQRCode(target)

		if err != nil {
			state.SetText("QR generation failed")
			return
		}

		selected = target

		address.SetText(target)

		qr.Image = img
		qr.Refresh()
		qr.Show()

		copyButton.Enable()

		state.SetText(
			"Scan this QR with another AURUM wallet",
		)
	}

	reload := func() {

		selected = ""
		known = map[string]string{}

		selector.ClearSelected()
		selector.SetOptions(nil)

		address.SetText("")
		qr.Hide()
		copyButton.Disable()

		if dirErr != nil {
			state.SetText("Wallet storage unavailable")
			return
		}

		wallets, err := listWallets(dir)

		if err != nil {
			state.SetText(err.Error())
			return
		}

		options := []string{}

		for _, v := range wallets {

			if !validSendAddress(v.Address) {
				continue
			}

			label := strings.TrimSpace(v.Alias) +
				" | " + v.Address

			known[label] = v.Address

			options = append(options, label)
		}

		selector.SetOptions(options)

		state.SetText("Select a saved wallet")

		if len(options) == 1 {
			selector.SetSelected(options[0])
		}
	}

	reload()

	return container.NewVScroll(container.NewVBox(

		heading("Receive AUR", 24),

		widget.NewLabel(
			"AURUM Testnet 2",
		),

		selector,

		widget.NewButton(
			"Reload wallets", reload,
		),

		widget.NewSeparator(),

		widget.NewLabel("Your public wallet address"),

		address,

		copyButton,

		container.NewCenter(qr),

		state,

		widget.NewSeparator(),

		widget.NewLabel(
			"Share only your public address.",
		),

		widget.NewLabel(
			"Never share your recovery phrase.",
		),
	))
}
