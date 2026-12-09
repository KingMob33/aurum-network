package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"

	engine "aurum.local/chat-p2p"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

const sendFee uint64 = 10000
const maxUnits uint64 = 100000000000000

var amountPattern = regexp.MustCompile(
	`^[0-9]{1,7}(\.[0-9]{1,8})?$`,
)

var hashPattern = regexp.MustCompile(
	`^[A-F0-9]{64}$`,
)

func parseAmount(s string) (uint64, error) {

	s = strings.TrimSpace(s)

	if !amountPattern.MatchString(s) {
		return 0, errors.New(
			"Use decimal AUR, maximum 8 decimals",
		)
	}

	parts := strings.SplitN(s, ".", 2)

	whole, err := strconv.ParseUint(parts[0], 10, 64)

	if err != nil || whole > 1000000 {
		return 0, errors.New("Invalid amount")
	}

	var fraction uint64

	if len(parts) == 2 {
		f := parts[1] + strings.Repeat(
			"0", 8-len(parts[1]),
		)

		fraction, err = strconv.ParseUint(f, 10, 64)

		if err != nil {
			return 0, errors.New("Invalid amount")
		}
	}

	units := whole*100000000 + fraction

	if units == 0 || units > maxUnits {
		return 0, errors.New("Invalid amount")
	}

	return units, nil
}

func validSendAddress(a string) bool {

	if !addressPattern.MatchString(a) {
		return false
	}

	const alphabet = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"

	gen := [...]uint32{
		0x3b6a57b2, 0x26508e6d,
		0x1ea119fa, 0x3d4233dd,
		0x2a1462b3,
	}

	chk := uint32(1)

	step := func(v byte) {

		top := chk >> 25
		chk = ((chk & 0x1ffffff) << 5) ^ uint32(v)

		for i, g := range gen {
			if (top>>i)&1 == 1 {
				chk ^= g
			}
		}
	}

	for _, c := range []byte("aur") {
		step(c >> 5)
	}

	step(0)

	for _, c := range []byte("aur") {
		step(c & 31)
	}

	for _, c := range []byte(a[4:]) {
		v := strings.IndexByte(alphabet, c)

		if v < 0 {
			return false
		}

		step(byte(v))
	}

	return chk == 1
}

func canonicalNumber(s string) (uint64, error) {

	n, err := strconv.ParseUint(s, 10, 64)

	if err != nil || strconv.FormatUint(n, 10) != s {
		return 0, errors.New("Invalid chain integer")
	}

	return n, nil
}

func accountInfo(
	client *http.Client,
	address string,
) (string, string, error) {

	var result struct {
		Account struct {
			Type     string `json:"@type"`
			Address  string `json:"address"`
			Number   string `json:"account_number"`
			Sequence string `json:"sequence"`
		} `json:"account"`
	}

	err := getJSON(
		client,
		"/cosmos/auth/v1beta1/accounts/"+address,
		&result,
	)

	if err != nil {
		return "", "", err
	}

	a := result.Account

	if a.Type != "/cosmos.auth.v1beta1.BaseAccount" ||
		a.Address != address {
		return "", "", errors.New("Unexpected account")
	}

	if _, err := canonicalNumber(a.Number); err != nil {
		return "", "", err
	}

	if _, err := canonicalNumber(a.Sequence); err != nil {
		return "", "", err
	}

	return a.Number, a.Sequence, nil
}

func availableUnits(
	client *http.Client,
	address string,
) (uint64, error) {

	var result struct {
		Balance struct {
			Denom  string `json:"denom"`
			Amount string `json:"amount"`
		} `json:"balance"`
	}

	err := getJSON(
		client,
		"/cosmos/bank/v1beta1/balances/"+
			address+"/by_denom?denom=uaur",
		&result,
	)

	if err != nil {
		return 0, err
	}

	if result.Balance.Denom != "uaur" {
		return 0, errors.New("Unexpected denomination")
	}

	units, err := canonicalNumber(result.Balance.Amount)

	if err != nil || units > maxUnits {
		return 0, errors.New("Invalid balance")
	}

	return units, nil
}

type pendingTransfer struct {
	Operation   string `json:"operation,omitempty"`
	Validator   string `json:"validator,omitempty"`
	Destination string `json:"destination,omitempty"`

	Hash    string `json:"txhash"`
	From    string `json:"from"`
	To      string `json:"to"`
	Amount  string `json:"amount_uaur"`
	Timeout string `json:"timeout_height"`
}

func pendingPath(dir, address string) string {
	return filepath.Join(dir, address+".pending")
}

func walletOperationLock(
	dir, address string,
) (func(), error) {

	if !validSendAddress(address) {
		return nil, errors.New("Invalid wallet")
	}

	if err := ensureVaultDir(dir); err != nil {
		return nil, err
	}

	path := filepath.Join(dir, address+".lock")

	fd, err := syscall.Open(
		path,
		syscall.O_CREAT|syscall.O_RDWR|
			syscall.O_NOFOLLOW|syscall.O_CLOEXEC,
		0600,
	)

	if err != nil {
		return nil, err
	}

	f := os.NewFile(uintptr(fd), path)

	info, err := f.Stat()

	if err != nil ||
		!info.Mode().IsRegular() ||
		info.Mode().Perm() != 0600 {
		f.Close()
		return nil, errors.New("Unsafe lock file")
	}

	if err := syscall.Flock(
		fd, syscall.LOCK_EX|syscall.LOCK_NB,
	); err != nil {
		f.Close()
		return nil, errors.New(
			"Another wallet operation is active",
		)
	}

	return func() {
		syscall.Flock(fd, syscall.LOCK_UN)
		f.Close()
	}, nil
}

func syncDirectory(dir string) error {

	f, err := os.Open(dir)

	if err != nil {
		return err
	}

	defer f.Close()

	return f.Sync()
}

func savePending(
	dir string,
	p pendingTransfer,
) error {

	data, err := json.Marshal(p)

	if err != nil {
		return err
	}

	f, err := os.CreateTemp(dir, ".pending-*")

	if err != nil {
		return err
	}

	defer os.Remove(f.Name())
	defer f.Close()

	if _, err := f.Write(data); err != nil {
		return err
	}

	if err := f.Sync(); err != nil {
		return err
	}

	if err := f.Close(); err != nil {
		return err
	}

	if err := os.Link(
		f.Name(), pendingPath(dir, p.From),
	); err != nil {
		return err
	}

	return syncDirectory(dir)
}

func loadPending(
	dir, address string,
) (pendingTransfer, error) {

	var p pendingTransfer

	path := pendingPath(dir, address)

	fd, err := syscall.Open(
		path,
		syscall.O_RDONLY|syscall.O_NOFOLLOW|
			syscall.O_CLOEXEC|syscall.O_NONBLOCK,
		0,
	)

	if err != nil {
		return p, err
	}

	f := os.NewFile(uintptr(fd), path)
	defer f.Close()

	info, err := f.Stat()

	if err != nil ||
		!info.Mode().IsRegular() ||
		info.Mode().Perm() != 0600 {
		return p, errors.New("Unsafe pending journal")
	}

	b, err := io.ReadAll(io.LimitReader(f, 4097))

	if err != nil || len(b) > 4096 {
		return p, errors.New("Invalid pending journal")
	}

	if err := json.Unmarshal(b, &p); err != nil {
		return p, errors.New("Invalid pending journal")
	}

	if p.From != address ||
		!validPendingIntent(p) ||
		!hashPattern.MatchString(p.Hash) {
		return p, errors.New("Invalid pending journal")
	}

	return p, nil
}

type txResult struct {
	Response struct {
		Hash   string  `json:"txhash"`
		Height string  `json:"height"`
		Code   *uint32 `json:"code"`
	} `json:"tx_response"`
}

func broadcastOnce(
	client *http.Client,
	raw string,
) (txResult, error) {

	var result txResult

	payload, err := json.Marshal(map[string]string{
		"tx_bytes": raw,
		"mode":     "BROADCAST_MODE_SYNC",
	})

	if err != nil {
		return result, err
	}

	response, err := client.Post(
		api+"/cosmos/tx/v1beta1/txs",
		"application/json",
		bytes.NewReader(payload),
	)

	if err != nil {
		return result, err
	}

	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return result, fmt.Errorf(
			"Broadcast HTTP %d",
			response.StatusCode,
		)
	}

	data, err := io.ReadAll(
		io.LimitReader(response.Body, 524289),
	)

	if err != nil || len(data) > 524288 {
		return result, errors.New("Invalid response")
	}

	err = json.Unmarshal(data, &result)

	return result, err
}

func executeSend(
	client *http.Client,
	dir, from, to string,
	units uint64,
	password []byte,
) (string, error) {

	if client == nil ||
		!validSendAddress(from) ||
		!validSendAddress(to) ||
		from == to ||
		units == 0 ||
		units > maxUnits-sendFee {
		return "", errors.New("Invalid transfer")
	}

	release, err := walletOperationLock(dir, from)

	if err != nil {
		return "", err
	}

	defer release()

	if _, err := os.Lstat(
		pendingPath(dir, from),
	); err == nil {
		return "", errors.New(
			"Pending transaction exists. Check it first.",
		)
	} else if !os.IsNotExist(err) {
		return "", err
	}

	if _, err := getHeight(client); err != nil {
		return "", err
	}

	balance, err := availableUnits(client, from)

	if err != nil {
		return "", err
	}

	if balance < units+sendFee {
		return "", errors.New(
			"Insufficient balance including fee",
		)
	}

	account, sequence, err := accountInfo(client, from)

	if err != nil {
		return "", err
	}

	secret, err := unlockWallet(dir, from, password)

	if err != nil {
		return "", err
	}

	defer clear(secret)

	height, err := getHeight(client)

	if err != nil {
		return "", err
	}

	amount := strconv.FormatUint(units, 10)

	signed, err := engine.SignTransfer(
		string(secret),
		from, to, amount,
		account, sequence, height,
	)

	clear(secret)

	if err != nil {
		return "", err
	}

	var tx struct {
		Raw     string `json:"tx_bytes"`
		Hash    string `json:"txhash"`
		Timeout string `json:"timeout_height"`
	}

	if err := json.Unmarshal(
		[]byte(signed), &tx,
	); err != nil {
		return "", err
	}

	raw, err := base64.StdEncoding.DecodeString(tx.Raw)

	if err != nil || len(raw) == 0 || len(raw) > 4096 {
		return "", errors.New("Invalid signed transaction")
	}

	actualHash := fmt.Sprintf(
		"%X", sha256.Sum256(raw),
	)

	h, err := canonicalNumber(height)

	if err != nil || h > ^uint64(0)-30 {
		return "", errors.New("Invalid signing height")
	}

	if tx.Hash != actualHash ||
		tx.Timeout != strconv.FormatUint(h+30, 10) {
		return "", errors.New(
			"Signed transaction integrity failure",
		)
	}

	p := pendingTransfer{
		Hash:    tx.Hash,
		From:    from,
		To:      to,
		Amount:  amount,
		Timeout: tx.Timeout,
	}

	// Persist TXID before any network submission.
	if err := savePending(dir, p); err != nil {
		return "", errors.New(
			"Journal write failed. Broadcast cancelled.",
		)
	}

	// Exactly one application-level broadcast attempt.
	result, err := broadcastOnce(client, tx.Raw)

	if err != nil {
		return tx.Hash, errors.New(
			"Broadcast outcome uncertain. Check pending transaction. Do not resend.",
		)
	}

	r := result.Response

	if r.Hash != tx.Hash || r.Code == nil {
		return tx.Hash, errors.New(
			"Unexpected broadcast response. Check pending transaction.",
		)
	}

	if *r.Code != 0 {
		return tx.Hash, fmt.Errorf(
			"Broadcast returned code %d. Journal retained for review.",
			*r.Code,
		)
	}

	return tx.Hash, nil
}

func checkPending(
	client *http.Client,
	dir, from string,
) (string, error) {

	release, err := walletOperationLock(dir, from)

	if err != nil {
		return "", err
	}

	defer release()

	p, err := loadPending(dir, from)

	if os.IsNotExist(err) {
		return "No pending transaction", nil
	}

	if err != nil {
		return "", err
	}

	if _, err := getHeight(client); err != nil {
		return p.Hash, err
	}

	var result txResult

	if err := getJSON(
		client,
		"/cosmos/tx/v1beta1/txs/"+p.Hash,
		&result,
	); err != nil {
		return p.Hash, errors.New(
			"Confirmation unavailable. Journal retained.",
		)
	}

	r := result.Response

	h, err := canonicalNumber(r.Height)

	if err != nil || h == 0 ||
		r.Hash != p.Hash || r.Code == nil {
		return p.Hash, errors.New(
			"Invalid confirmation response",
		)
	}

	if err := os.Remove(
		pendingPath(dir, from),
	); err != nil {
		return p.Hash, err
	}

	if err := syncDirectory(dir); err != nil {
		return p.Hash, err
	}

	return fmt.Sprintf(
		"Included in block %d - code %d\nTXID: %s",
		h, *r.Code, p.Hash,
	), nil
}

func newSendView(
	w fyne.Window,
	client *http.Client,
	clientErr error,
) fyne.CanvasObject {

	dir, dirErr := walletVaultDir()

	state := widget.NewLabel("Select a saved wallet")
	state.Wrapping = fyne.TextWrapWord

	sender := widget.NewSelect(nil, nil)
	sender.PlaceHolder = "Sender wallet"

	recipient := widget.NewEntry()
	recipient.SetPlaceHolder("aur1...")

	amount := widget.NewEntry()
	amount.SetPlaceHolder("0.05000000")

	known := map[string]string{}
	busy := false

	reload := func() {

		if busy {
			return
		}

		if dirErr != nil {
			state.SetText("Wallet storage unavailable")
			return
		}

		wallets, err := listWallets(dir)

		if err != nil {
			state.SetText(err.Error())
			return
		}

		sender.ClearSelected()

		known = map[string]string{}
		options := []string{}

		for _, v := range wallets {

			label := v.Alias + " | " + v.Address

			known[label] = v.Address
			options = append(options, label)
		}

		sender.SetOptions(options)

		if len(options) == 1 {
			sender.SetSelected(options[0])
		}
	}

	sendButton := widget.NewButton("Review transfer", func() {

		if busy {
			return
		}

		if clientErr != nil || client == nil || dirErr != nil {
			state.SetText("Wallet or network unavailable")
			return
		}

		from := known[sender.Selected]
		to := strings.TrimSpace(recipient.Text)

		units, err := parseAmount(amount.Text)

		if err != nil ||
			!validSendAddress(from) ||
			!validSendAddress(to) ||
			from == to {
			state.SetText(
				"Check sender, recipient checksum and amount.",
			)
			return
		}

		password := widget.NewPasswordEntry()
		password.SetPlaceHolder("Wallet encryption password")

		details := widget.NewLabel(fmt.Sprintf(
			"TESTNET 2 ONLY\n\nFrom:\n%s\n\nTo:\n%s\n\nAmount: %s\nFee: %s\nTotal: %s",
			from, to,
			formatAUR(units),
			formatAUR(sendFee),
			formatAUR(units+sendFee),
		))

		details.Wrapping = fyne.TextWrapWord

		feedback := widget.NewLabel("")
		feedback.Wrapping = fyne.TextWrapWord

		var d *dialog.CustomDialog

		confirm := widget.NewButton(
			"Confirm and send",
			func() {

				if busy {
					return
				}

				pw := []byte(password.Text)

				if err := validatePassword(pw); err != nil {
					clear(pw)
					feedback.SetText(err.Error())
					return
				}

				busy = true
				password.SetText("")
				d.Hide()

				state.SetText("Verifying and signing locally...")

				go func() {

					defer clear(pw)

					hash, err := executeSend(
						client, dir,
						from, to, units, pw,
					)

					fyne.Do(func() {

						busy = false

						if err != nil {
							state.SetText(
								err.Error() + "\n" + hash,
							)
							return
						}

						state.SetText(
							"Accepted by node. Awaiting block confirmation.\nTXID: " +
								hash +
								"\nPress Check pending transaction.",
						)
					})
				}()
			},
		)

		confirm.Importance = widget.HighImportance

		d = dialog.NewCustom(
			"Review AUR transfer",
			"Cancel",
			container.NewVBox(
				details, password,
				feedback, confirm,
			),
			w,
		)

		d.SetOnClosed(func() {
			password.SetText("")
		})

		d.Resize(fyne.NewSize(650, 470))
		d.Show()
	})

	sendButton.Importance = widget.HighImportance

	checkButton := widget.NewButton(
		"Check pending transaction",
		func() {

			if busy {
				return
			}

			from := known[sender.Selected]

			if from == "" || client == nil || dirErr != nil {
				state.SetText("Select an available wallet")
				return
			}

			busy = true
			state.SetText("Checking transaction...")

			go func() {

				text, err := checkPending(
					client, dir, from,
				)

				fyne.Do(func() {

					busy = false

					if err != nil {
						state.SetText(err.Error() + "\n" + text)
						return
					}

					state.SetText(text)
				})
			}()
		},
	)

	reload()

	return container.NewVScroll(container.NewVBox(

		heading("Send AUR", 24),

		widget.NewLabel(
			"Testnet 2 - Local signature",
		),

		widget.NewLabel("Sender wallet"),
		sender,

		widget.NewButton("Reload wallets", reload),

		widget.NewLabel("Recipient address"),
		recipient,

		widget.NewLabel("Amount in AUR"),
		amount,

		widget.NewLabel(
			"Fixed network fee: 0.00010000 AUR",
		),

		sendButton,
		checkButton,

		widget.NewSeparator(),
		state,
	))
}
