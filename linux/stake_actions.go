package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"strconv"
	"strings"

	engine "aurum.local/chat-p2p"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

func validValidator(a string) bool {

	if !validatorPattern.MatchString(a) {
		return false
	}

	const hrp = "aurvaloper"
	const alphabet = "qpzry9x8gf2tvdw0s3jn54khce6mua7l"

	gen := [...]uint32{
		0x3b6a57b2, 0x26508e6d, 0x1ea119fa,
		0x3d4233dd, 0x2a1462b3,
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

	for _, c := range []byte(hrp) {
		step(c >> 5)
	}

	step(0)

	for _, c := range []byte(hrp) {
		step(c & 31)
	}

	for _, c := range []byte(a[len(hrp)+1:]) {
		v := strings.IndexByte(alphabet, c)

		if v < 0 {
			return false
		}

		step(byte(v))
	}

	return chk == 1
}

func validStakeIntent(
	op, from, src, dst string,
	units uint64,
) bool {

	if !validSendAddress(from) ||
		!validValidator(src) ||
		units > maxUnits {
		return false
	}

	switch op {

	case "claim":
		return units == 0 && dst == ""

	case "delegate", "undelegate":
		return units > 0 && dst == ""

	case "redelegate":
		return units > 0 &&
			validValidator(dst) &&
			src != dst
	}

	return false
}

func validPendingIntent(p pendingTransfer) bool {

	units, err := canonicalNumber(p.Amount)

	if err != nil {
		return false
	}

	timeout, err := canonicalNumber(p.Timeout)

	if err != nil || timeout == 0 {
		return false
	}

	if p.Operation == "" {
		return validSendAddress(p.From) &&
			validSendAddress(p.To) &&
			p.From != p.To &&
			units > 0 &&
			units <= maxUnits-sendFee
	}

	return p.To == "" &&
		validStakeIntent(
			p.Operation, p.From,
			p.Validator, p.Destination, units,
		)
}

func loadStakeData(
	client *http.Client,
	from string,
) (stakingSnapshot, error) {

	var s stakingSnapshot

	if client == nil || !validSendAddress(from) {
		return s, errors.New("Invalid wallet")
	}

	height, err := getHeight(client)

	if err != nil {
		return s, err
	}

	before, err := canonicalNumber(height)

	if err != nil {
		return s, err
	}

	s, err = stakingSnapshotFor(client, from, before)
	if err != nil {
		return s, err
	}
	if _, local := localPortfolioClient(client); local {
		if _, _, err := formatStakingSnapshot(s, from, before); err != nil {
			return s, err
		}
	}

	if _, err := verifySnapshot(
		s.snapshotHeader, from, before,
	); err != nil {
		return s, err
	}

	if len(s.Validators) == 0 ||
		len(s.Validators) > 100 ||
		s.Delegations == nil ||
		len(s.Delegations) > 100 ||
		s.Rewards == nil ||
		len(s.Rewards) > 100 {

		return s, errors.New("Invalid staking data")
	}

	seen := map[string]bool{}

	for _, v := range s.Validators {

		if !validValidator(v.Address) ||
			v.Jailed == nil ||
			seen[v.Address] ||
			len(v.Moniker) > 256 {

			return s, errors.New("Invalid validator data")
		}

		seen[v.Address] = true
	}

	return s, nil
}

func stakePolicy(
	s stakingSnapshot,
	op, from, src, dst string,
	units, balance uint64,
) error {

	if !validStakeIntent(op, from, src, dst, units) {
		return errors.New("Invalid staking operation")
	}

	// Staking changes may also settle existing rewards.
	if s.WithdrawAddress != from {
		return errors.New(
			"Withdrawal address differs from wallet. Operation blocked.",
		)
	}

	if balance < sendFee {
		return errors.New("Insufficient liquid AUR for fee")
	}

	validators := map[string]validatorRow{}

	for _, v := range s.Validators {
		validators[v.Address] = v
	}

	source, ok := validators[src]

	if !ok {
		return errors.New("Unknown source validator")
	}

	bonded := func(v validatorRow) bool {
		return v.Jailed != nil &&
			!*v.Jailed &&
			v.Status == "BOND_STATUS_BONDED"
	}

	if op == "delegate" {

		if !bonded(source) {
			return errors.New("Validator is not active")
		}

		if units > balance-sendFee {
			return errors.New("Insufficient balance including fee")
		}

		return nil
	}

	delegated := uint64(0)
	found := false

	for _, row := range s.Delegations {

		if row.Validator != src {
			continue
		}

		if found {
			return errors.New("Duplicate delegation")
		}

		n, err := canonicalNumber(row.Amount)

		if err != nil || n > maxUnits {
			return errors.New("Invalid delegation amount")
		}

		delegated = n
		found = true
	}

	if !found || delegated == 0 {
		return errors.New("No delegation to this validator")
	}

	if op == "claim" {

		for _, row := range s.Rewards {

			if row.Validator != src {
				continue
			}

			reward, err := chainDecimal(row.Amount)

			if err != nil || reward.Sign() <= 0 {
				return errors.New("No available reward")
			}

			if reward.Cmp(
				big.NewRat(1, 1),
			) < 0 {
				return errors.New("Reward below one uaur")
			}

			return nil
		}

		return errors.New("No available reward")
	}

	if units > delegated {
		return errors.New("Amount exceeds delegation")
	}

	if op == "redelegate" {

		destination, ok := validators[dst]

		if !ok || !bonded(destination) {
			return errors.New("Destination validator is not active")
		}
	}

	return nil
}

func executeStake(
	client *http.Client,
	dir, op, from, src, dst string,
	units uint64,
	password []byte,
) (string, error) {

	if client == nil ||
		!validStakeIntent(op, from, src, dst, units) {

		return "", errors.New("Invalid staking request")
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

	s, err := loadStakeData(client, from)

	if err != nil {
		return "", err
	}

	balance, err := availableUnits(client, from)

	if err != nil {
		return "", err
	}

	if err := stakePolicy(
		s, op, from, src, dst, units, balance,
	); err != nil {
		return "", err
	}

	account, sequence, err := accountInfo(client, from)

	if err != nil {
		return "", err
	}

	height, err := getHeight(client)

	if err != nil {
		return "", err
	}

	h, err := canonicalNumber(height)
	sh, e2 := canonicalNumber(s.Height)

	if err != nil || e2 != nil ||
		h < sh || h-sh > 20 ||
		h > ^uint64(0)-30 {

		return "", errors.New("Staking snapshot is stale")
	}

	secret, err := unlockWallet(dir, from, password)

	if err != nil {
		return "", err
	}

	defer clear(secret)

	amount := strconv.FormatUint(units, 10)

	signed, err := engine.SignStake(
		string(secret),
		op, from, src, dst, amount,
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

	if err != nil ||
		len(raw) == 0 ||
		len(raw) > 4096 {

		return "", errors.New("Invalid signed transaction")
	}

	if tx.Hash != fmt.Sprintf(
		"%X", sha256.Sum256(raw),
	) || tx.Timeout != strconv.FormatUint(h+30, 10) {

		return "", errors.New("Signature envelope mismatch")
	}

	p := pendingTransfer{
		Hash:        tx.Hash,
		From:        from,
		Amount:      amount,
		Timeout:     tx.Timeout,
		Operation:   op,
		Validator:   src,
		Destination: dst,
	}

	if !validPendingIntent(p) {
		return "", errors.New("Invalid journal data")
	}

	if err := savePending(dir, p); err != nil {
		return "", errors.New(
			"Journal write failed. Nothing broadcast.",
		)
	}

	result, err := broadcastOnce(client, tx.Raw)

	if err != nil {
		return tx.Hash, errors.New(
			"Broadcast uncertain. Check pending. Do not resend.",
		)
	}

	r := result.Response

	if r.Hash != tx.Hash || r.Code == nil {
		return tx.Hash, errors.New(
			"Unexpected response. Journal retained.",
		)
	}

	if *r.Code != 0 {
		return tx.Hash, fmt.Errorf(
			"Broadcast code %d. Journal retained.",
			*r.Code,
		)
	}

	return tx.Hash, nil
}

func newStakeActions(
	w fyne.Window,
	client *http.Client,
	target func() string,
) fyne.CanvasObject {

	dir, dirErr := walletVaultDir()

	state := widget.NewLabel(
		"Select your wallet in Accounts, then load validators.",
	)

	state.Wrapping = fyne.TextWrapWord

	account := widget.NewLabel("")
	account.Wrapping = fyne.TextWrapWord

	op := widget.NewSelect(
		[]string{
			"delegate",
			"undelegate",
			"redelegate",
			"claim",
		}, nil,
	)

	src := widget.NewSelect(nil, nil)
	src.PlaceHolder = "Source validator"

	dst := widget.NewSelect(nil, nil)
	dst.PlaceHolder = "Destination validator"

	amount := widget.NewEntry()
	amount.SetPlaceHolder("0.05")

	known := map[string]string{}
	loadedFrom := ""
	busy := false

	op.OnChanged = func(v string) {

		if v == "redelegate" {
			dst.Enable()
		} else {
			dst.ClearSelected()
			dst.Disable()
		}

		if v == "claim" {
			amount.Disable()
		} else {
			amount.Enable()
		}
	}

	op.SetSelected("delegate")

	load := widget.NewButton(
		"Load validators",
		func() {

			if busy {
				return
			}

			from := target()

			if dirErr != nil ||
				client == nil ||
				!validSendAddress(from) {

				state.SetText("Select a local wallet")
				return
			}

			if _, err := readVault(dir, from); err != nil {

				state.SetText("Selected address is not a saved wallet")
				return
			}

			known = map[string]string{}
			loadedFrom = ""

			src.ClearSelected()
			dst.ClearSelected()

			src.SetOptions(nil)
			dst.SetOptions(nil)

			busy = true

			account.SetText(from)
			state.SetText("Loading validators...")

			go func() {

				s, err := loadStakeData(client, from)

				fyne.Do(func() {

					busy = false

					if err != nil {

						state.SetText(
							err.Error() +
								"\nWait at least 5 seconds and refresh.",
						)

						return
					}

					options := []string{}

					for _, v := range s.Validators {

						label := v.Moniker + " | " + v.Address

						known[label] = v.Address

						options = append(options, label)
					}

					src.SetOptions(options)
					dst.SetOptions(options)

					loadedFrom = from

					state.SetText(fmt.Sprintf(
						"%d validators loaded. Select operation.",
						len(options),
					))
				})
			}()
		},
	)

	review := widget.NewButton(
		"Review staking operation",
		func() {

			if busy {
				return
			}

			from := target()

			if from == "" || from != loadedFrom {
				state.SetText("Load validators for current wallet")
				return
			}

			action := op.Selected
			source := known[src.Selected]

			destination := ""

			if action == "redelegate" {
				destination = known[dst.Selected]
			}

			var units uint64
			var err error

			if action != "claim" {

				units, err = parseAmount(amount.Text)

				if err != nil {
					state.SetText(err.Error())
					return
				}
			}

			if !validStakeIntent(
				action, from, source, destination, units,
			) {
				state.SetText("Check operation and validator selection")
				return
			}

			password := widget.NewPasswordEntry()
			password.SetPlaceHolder("Wallet password")

			detail := fmt.Sprintf(
				"TESTNET 2 ONLY\n\nOperation: %s\nWallet:\n%s\n\nValidator:\n%s\n",
				action, from, source,
			)

			if destination != "" {
				detail += "\nDestination:\n" + destination + "\n"
			}

			if action != "claim" {
				detail += "\nAmount: " + formatAUR(units)
			} else {
				detail += "\nClaim rewards to your wallet"
			}

			detail += "\nFee: " + formatAUR(sendFee)

			if action == "undelegate" {
				detail += "\nFunds enter the network unbonding period."
			}

			if action == "redelegate" {
				detail += "\nNetwork redelegation restrictions apply."
			}

			description := widget.NewLabel(detail)
			description.Wrapping = fyne.TextWrapWord

			feedback := widget.NewLabel("")
			feedback.Wrapping = fyne.TextWrapWord

			var d *dialog.CustomDialog

			confirm := widget.NewButton(
				"Confirm and sign",
				func() {

					if busy {
						return
					}

					if target() != from {
						feedback.SetText("Wallet selection changed")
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

					state.SetText(
						"Validating staking conditions and signing...",
					)

					go func() {

						defer clear(pw)

						hash, err := executeStake(
							client, dir,
							action, from,
							source, destination,
							units, pw,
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
								"Accepted by node. Awaiting confirmation.\nTXID: " +
									hash +
									"\nPress Check pending transaction.",
							)
						})
					}()
				},
			)

			confirm.Importance = widget.HighImportance

			d = dialog.NewCustom(
				"Review staking",
				"Cancel",
				container.NewVBox(
					description, password,
					feedback, confirm,
				), w,
			)

			d.SetOnClosed(func() {
				password.SetText("")
			})

			d.Resize(fyne.NewSize(680, 520))
			d.Show()
		},
	)

	review.Importance = widget.HighImportance

	check := widget.NewButton(
		"Check pending transaction",
		func() {

			if busy || dirErr != nil || client == nil {
				return
			}

			from := target()

			if !validSendAddress(from) {
				state.SetText("Select wallet first")
				return
			}

			busy = true
			state.SetText("Checking pending transaction...")

			go func() {

				result, err := checkPending(
					client, dir, from,
				)

				fyne.Do(func() {

					busy = false

					if err != nil {
						state.SetText(err.Error() + "\n" + result)
						return
					}

					state.SetText(result)
				})
			}()
		},
	)

	return container.NewVScroll(container.NewVBox(

		heading("Staking operations", 24),

		widget.NewLabel(
			"Local signature - Testnet 2",
		),

		account, load,

		widget.NewLabel("Operation"),
		op,

		widget.NewLabel("Validator"),
		src,

		widget.NewLabel("Destination - redelegate only"),
		dst,

		widget.NewLabel("Amount in AUR - except claim"),
		amount,

		widget.NewLabel(
			"Fixed fee: 0.00010000 AUR",
		),

		review, check,

		widget.NewSeparator(),
		state,
	))
}
