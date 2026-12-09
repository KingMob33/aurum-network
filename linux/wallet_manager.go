package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	engine "aurum.local/chat-p2p"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

func listWallets(dir string) ([]walletVault, error) {

	if err := ensureVaultDir(dir); err != nil {
		return nil, err
	}

	entries, err := os.ReadDir(dir)

	if err != nil {
		return nil, err
	}

	wallets := make([]walletVault, 0)

	for _, entry := range entries {

		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}

		address := strings.TrimSuffix(
			entry.Name(), ".json",
		)

		v, err := readVault(dir, address)

		if err != nil {
			return nil, errors.New(
				"Invalid wallet file. Storage review required.",
			)
		}

		// Do not retain encrypted payload in the UI list.
		v.Ciphertext = nil
		v.Salt = nil
		v.Nonce = nil

		wallets = append(wallets, v)
	}

	return wallets, nil
}

func newWalletManager(
	w fyne.Window,
	onSelect func(string) error,
) fyne.CanvasObject {

	dir, dirErr := walletVaultDir()

	state := widget.NewLabel(
		"All wallets are locked",
	)

	state.Wrapping = fyne.TextWrapWord

	selector := widget.NewSelect(nil, nil)
	selector.PlaceHolder = "Select a saved wallet"

	known := make(map[string]string)

	reload := func() {

		selector.ClearSelected()
		selector.SetOptions(nil)

		known = make(map[string]string)

		if dirErr != nil {
			state.SetText("Wallet storage unavailable")
			return
		}

		wallets, err := listWallets(dir)

		if err != nil {
			state.SetText(err.Error())
			return
		}

		options := make([]string, 0, len(wallets))

		for _, v := range wallets {

			label := v.Alias + " | " + v.Address

			known[label] = v.Address

			options = append(options, label)
		}

		selector.SetOptions(options)

		state.SetText(fmt.Sprintf(
			"%d saved wallet(s) - All locked",
			len(wallets),
		))
	}

	openEditor := func(create bool) {

		if dirErr != nil {
			dialog.ShowError(dirErr, w)
			return
		}

		alias := widget.NewEntry()
		alias.SetPlaceHolder("Wallet alias")

		password := widget.NewPasswordEntry()
		password.SetPlaceHolder("At least 12 bytes")

		confirm := widget.NewPasswordEntry()
		confirm.SetPlaceHolder("Repeat password")

		phrase := widget.NewPasswordEntry()
		phrase.SetPlaceHolder("Recovery phrase")

		warning := widget.NewLabel(
			"TESTNET ONLY. Never use a real-funds recovery phrase.",
		)

		warning.Wrapping = fyne.TextWrapWord

		feedback := widget.NewLabel("")
		feedback.Wrapping = fyne.TextWrapWord

		seedDisplay := widget.NewLabel("")
		seedDisplay.Wrapping = fyne.TextWrapWord

		recorded := widget.NewCheck(
			"I have recorded the recovery phrase offline",
			nil,
		)

		var generated string

		content := container.NewVBox(
			warning,
			widget.NewLabel("Wallet alias"),
			alias,
		)

		title := "Import Wallet"

		if create {

			title = "Create Wallet"

			var err error

			generated, err = engine.NewMnemonic()

			if err != nil {
				dialog.ShowError(
					errors.New("Recovery phrase generation failed"),
					w,
				)
				return
			}

			seedDisplay.SetText(generated)

			content.Add(widget.NewLabel(
				"Record your recovery phrase privately:",
			))

			content.Add(seedDisplay)
			content.Add(recorded)

		} else {

			content.Add(widget.NewLabel(
				"Existing TESTNET recovery phrase",
			))

			content.Add(phrase)
		}

		content.Add(widget.NewLabel("Encryption password"))
		content.Add(password)

		content.Add(widget.NewLabel("Confirm password"))
		content.Add(confirm)

		content.Add(feedback)

		var d *dialog.CustomDialog

		save := widget.NewButton(
			"Save encrypted wallet",
			func() {

				if create && !recorded.Checked {
					feedback.SetText(
						"Record the recovery phrase first.",
					)
					return
				}

				if password.Text != confirm.Text {
					feedback.SetText(
						"Passwords do not match.",
					)
					return
				}

				secret := phrase.Text

				if create {
					secret = generated
				}

				pw := []byte(password.Text)
				defer clear(pw)

				address, err := saveWallet(
					dir,
					alias.Text,
					secret,
					pw,
				)

				secret = ""

				if err != nil {
					feedback.SetText(err.Error())
					return
				}

				d.Hide()

				reload()

				for label, value := range known {
					if value == address {
						selector.SetSelected(label)
						break
					}
				}

				state.SetText(
					"Wallet saved and encrypted. Locked.",
				)

				dialog.ShowInformation(
					"Wallet saved",
					"Your encrypted wallet is ready.",
					w,
				)
			},
		)

		save.Importance = widget.HighImportance

		content.Add(save)

		d = dialog.NewCustom(
			title, "Cancel", content, w,
		)

		d.SetOnClosed(func() {

			generated = ""

			seedDisplay.SetText("")
			phrase.SetText("")
			password.SetText("")
			confirm.SetText("")
		})

		d.Resize(fyne.NewSize(680, 520))
		d.Show()
	}

	createButton := widget.NewButton(
		"Create Wallet",
		func() { openEditor(true) },
	)

	createButton.Importance = widget.HighImportance

	importButton := widget.NewButton(
		"Import Wallet",
		func() { openEditor(false) },
	)

	selectButton := widget.NewButton(
		"Select Wallet for overview",
		func() {

			address := known[selector.Selected]

			if address == "" {
				state.SetText("Select a saved wallet first")
				return
			}

			if err := onSelect(address); err != nil {
				state.SetText(err.Error())
				return
			}

			state.SetText(
				"Selected. Open Wallet to refresh balance. Keys remain locked.",
			)
		},
	)

	verifyButton := widget.NewButton(
		"Verify Wallet password",
		func() {

			address := known[selector.Selected]

			if address == "" {
				state.SetText("Select a saved wallet first")
				return
			}

			password := widget.NewPasswordEntry()

			password.SetPlaceHolder("Wallet password")

			feedback := widget.NewLabel("")
			feedback.Wrapping = fyne.TextWrapWord

			var d *dialog.CustomDialog

			verify := widget.NewButton(
				"Verify",
				func() {

					pw := []byte(password.Text)

					secret, err := unlockWallet(
						dir, address, pw,
					)

					clear(pw)
					clear(secret)

					password.SetText("")

					if err != nil {
						feedback.SetText(
							"Wrong password or damaged wallet.",
						)
						return
					}

					d.Hide()

					state.SetText(
						"Password verified. Wallet remains locked.",
					)
				},
			)

			d = dialog.NewCustom(
				"Verify Wallet password",
				"Cancel",
				container.NewVBox(
					password, verify, feedback,
				),
				w,
			)

			d.SetOnClosed(func() {
				password.SetText("")
			})

			d.Resize(fyne.NewSize(480, 220))
			d.Show()
		},
	)

	reloadButton := widget.NewButton(
		"Reload saved wallets",
		reload,
	)

	reload()

	return container.NewVBox(

		heading("Wallet Manager", 24),

		widget.NewLabel(
			"Encrypted local storage - Testnet 2",
		),

		container.NewGridWithColumns(
			2, createButton, importButton,
		),

		widget.NewSeparator(),

		widget.NewLabel("Saved wallets"),

		selector,

		selectButton,
		verifyButton,
		reloadButton,

		state,

		widget.NewSeparator(),

		widget.NewLabel(
			"Argon2id + AES-256-GCM",
		),

		widget.NewLabel(
			"Recovery phrases are never saved in plaintext.",
		),

		widget.NewLabel(
			"No persistent unlocked session.",
		),
	)
}
