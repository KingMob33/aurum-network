package main

import (
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

type snapshotHeader struct {
	Chain   string `json:"chain"`
	Address string `json:"address"`
	Height  string `json:"height"`
}

type historyRow struct {
	Hash     string  `json:"hash"`
	Height   string  `json:"height"`
	Code     *uint32 `json:"code"`
	Received string  `json:"received"`
	Sent     string  `json:"sent"`
	Fee      string  `json:"fee"`
	Time     string  `json:"time"`
}

type historySnapshot struct {
	snapshotHeader
	Limited *bool        `json:"limited"`
	Rows    []historyRow `json:"rows"`
}

type validatorRow struct {
	Address    string `json:"address"`
	Moniker    string `json:"moniker"`
	Status     string `json:"status"`
	Jailed     *bool  `json:"jailed"`
	Tokens     string `json:"tokens"`
	Commission string `json:"commission"`
}

type stakeRow struct {
	Validator  string `json:"validator"`
	Amount     string `json:"amount"`
	Completion string `json:"completion_time"`
}

type stakingSnapshot struct {
	snapshotHeader

	Delegated        string `json:"delegated_total"`
	RewardsTotal     string `json:"reward_total"`
	UnbondingTotal   string `json:"unbonding_total"`
	UnbondingSeconds string `json:"unbonding_seconds"`
	WithdrawAddress  string `json:"withdraw_address"`

	Validators  []validatorRow `json:"validators"`
	Delegations []stakeRow     `json:"delegations"`
	Rewards     []stakeRow     `json:"rewards"`
	Unbonding   []stakeRow     `json:"unbonding"`
}

type portfolioItem struct {
	Title  string
	Detail string
	Hash   string
}

var decimalPattern = regexp.MustCompile(
	`^[0-9]{1,20}(\.[0-9]{1,18})?$`,
)

var validatorPattern = regexp.MustCompile(
	`^aurvaloper1[qpzry9x8gf2tvdw0s3jn54khce6mua7l]{38}$`,
)

func chainDecimal(s string) (*big.Rat, error) {

	if !decimalPattern.MatchString(s) {
		return nil, errors.New("Invalid chain decimal")
	}

	value, ok := new(big.Rat).SetString(s)

	if !ok || value.Sign() < 0 {
		return nil, errors.New("Invalid chain decimal")
	}

	return value, nil
}

func displayUnits(s string) (string, error) {

	n, err := canonicalNumber(s)

	if err != nil || n > maxUnits {
		return "", errors.New("Invalid token amount")
	}

	return formatAUR(n), nil
}

func displayRewards(s string) (string, error) {

	n, err := chainDecimal(s)

	if err != nil {
		return "", err
	}

	// Truncate fractional uaur, never round upwards.
	whole := new(big.Int).Quo(n.Num(), n.Denom())

	if !whole.IsUint64() || whole.Uint64() > maxUnits {
		return "", errors.New("Invalid reward amount")
	}

	return formatAUR(whole.Uint64()), nil
}

func verifySnapshot(
	h snapshotHeader,
	address string,
	before uint64,
) (uint64, error) {

	height, err := canonicalNumber(h.Height)

	if err != nil ||
		height == 0 ||
		height < before ||
		h.Chain != chain ||
		h.Address != address {

		return 0, errors.New("Unexpected or stale snapshot")
	}

	return height, nil
}

func readHistory(
	client *http.Client,
	address string,
	before uint64,
) ([]portfolioItem, string, error) {

	h, err := historySnapshotFor(client, address, before)
	if err != nil {
		return nil, "", err
	}
	_, local := localPortfolioClient(client)
	receivedLabel, sentLabel, feeLabel := "Received: ", "Sent: ", "Fee: "
	if local {
		receivedLabel, sentLabel, feeLabel = "Liquid credits: ", "Liquid debits (incl. fee): ", "Fee (included above): "
	}

	height, err := verifySnapshot(
		h.snapshotHeader, address, before,
	)

	if err != nil ||
		h.Rows == nil ||
		h.Limited == nil ||
		len(h.Rows) > 20 {
		return nil, "", errors.New("Invalid history snapshot")
	}

	items := []portfolioItem{}
	seen := map[string]bool{}

	for _, row := range h.Rows {

		block, err := canonicalNumber(row.Height)

		if err != nil ||
			block == 0 ||
			block > height ||
			row.Code == nil ||
			!hashPattern.MatchString(row.Hash) ||
			seen[row.Hash] {

			return nil, "", errors.New("Invalid history row")
		}

		seen[row.Hash] = true

		received, e1 := displayUnits(row.Received)
		sent, e2 := displayUnits(row.Sent)
		fee, e3 := displayUnits(row.Fee)

		if e1 != nil || e2 != nil || e3 != nil {
			return nil, "", errors.New("Invalid transaction amount")
		}

		title := "Confirmed"

		if *row.Code != 0 {
			title = fmt.Sprintf("Failed - code %d", *row.Code)
		}

		title += " | Block " + row.Height

		date := ""

		if row.Time != "" {
			if t, err := time.Parse(time.RFC3339Nano, row.Time); err == nil {
				date = t.Local().Format("2006-01-02 15:04:05") + "\n"
			}
		}

		items = append(items, portfolioItem{
			Title: title,
			Detail: date +
				receivedLabel + received +
				"\n" + sentLabel + sent +
				"\n" + feeLabel + fee +
				"\nTXID: " + row.Hash,
			Hash: row.Hash,
		})
	}

	status := fmt.Sprintf(
		"Block %d | %d recent transactions",
		height, len(items),
	)

	if *h.Limited {
		if local {
			status += " | Results limited by local index window"
		} else {
			status += " | Results limited by server"
		}
	}

	if local {
		status += " | Local index (block heights, not a complete archive)"
	}
	if len(items) == 0 {
		status += "\nNo matching transactions returned"
	}

	return items, status, nil
}

func readStaking(
	client *http.Client,
	address string,
	before uint64,
) ([]portfolioItem, string, error) {

	s, err := stakingSnapshotFor(client, address, before)
	if err != nil {
		return nil, "", err
	}
	return formatStakingSnapshot(s, address, before)
}

func formatStakingSnapshot(s stakingSnapshot, address string, before uint64) ([]portfolioItem, string, error) {
	height, err := verifySnapshot(
		s.snapshotHeader, address, before,
	)

	if err != nil ||
		len(s.Validators) == 0 ||
		len(s.Validators) > 100 ||
		s.Delegations == nil ||
		s.Rewards == nil ||
		s.Unbonding == nil ||
		len(s.Delegations) > 100 ||
		len(s.Rewards) > 100 ||
		len(s.Unbonding) > 700 {

		return nil, "", errors.New("Invalid staking snapshot")
	}

	delegated, e1 := displayUnits(s.Delegated)
	rewards, e2 := displayRewards(s.RewardsTotal)
	unbonding, e3 := displayUnits(s.UnbondingTotal)
	seconds, e4 := canonicalNumber(s.UnbondingSeconds)

	if e1 != nil || e2 != nil || e3 != nil ||
		e4 != nil || seconds == 0 {
		return nil, "", errors.New("Invalid staking totals")
	}

	items := []portfolioItem{
		{Title: "Total delegated", Detail: delegated},
		{Title: "Available rewards", Detail: rewards},
		{
			Title: "Unbonding",
			Detail: fmt.Sprintf(
				"%s\nUnbonding period: %.2f days",
				unbonding, float64(seconds)/86400,
			),
		},
	}

	if s.WithdrawAddress != "" {
		if !validSendAddress(s.WithdrawAddress) {
			return nil, "", errors.New("Invalid withdrawal address")
		}

		items = append(items, portfolioItem{
			Title:  "Reward withdrawal address",
			Detail: s.WithdrawAddress,
		})
	}

	names := map[string]string{}
	validators := []portfolioItem{}

	for _, v := range s.Validators {

		if !validatorPattern.MatchString(v.Address) ||
			v.Jailed == nil ||
			len(v.Moniker) > 256 {

			return nil, "", errors.New("Invalid validator")
		}

		if _, exists := names[v.Address]; exists {
			return nil, "", errors.New("Duplicate validator")
		}

		name := v.Moniker

		if name == "" {
			name = v.Address
		}

		names[v.Address] = name

		tokens, err := displayUnits(v.Tokens)
		commission, ec := chainDecimal(v.Commission)

		if err != nil || ec != nil ||
			commission.Cmp(big.NewRat(1, 1)) > 0 {
			return nil, "", errors.New("Invalid validator data")
		}

		status := ""

		switch v.Status {
		case "BOND_STATUS_BONDED":
			status = "Bonded"
		case "BOND_STATUS_UNBONDED":
			status = "Unbonded"
		case "BOND_STATUS_UNBONDING":
			status = "Unbonding"
		default:
			return nil, "", errors.New("Invalid validator status")
		}

		if *v.Jailed {
			status += " | Jailed"
		}

		percent := new(big.Rat).Mul(
			commission, big.NewRat(100, 1),
		)

		validators = append(validators, portfolioItem{
			Title: name,
			Detail: status +
				"\nStake: " + tokens +
				"\nCommission: " + percent.FloatString(2) + "%" +
				"\n" + v.Address,
		})
	}

	owned := map[string]bool{}

	addGroup := func(
		title string,
		rows []stakeRow,
		expected string,
		decimal bool,
		completion bool,
	) error {

		items = append(items, portfolioItem{
			Title: title,
		})

		total := new(big.Rat)
		seen := map[string]bool{}

		for _, row := range rows {

			if !validatorPattern.MatchString(row.Validator) {
				return errors.New("Invalid staking address")
			}

			if !completion && seen[row.Validator] {
				return errors.New("Duplicate staking entry")
			}

			seen[row.Validator] = true

			name, known := names[row.Validator]

			if !known {
				if !completion {
					return errors.New("Unknown validator")
				}
				name = row.Validator
			}

			if decimal && !owned[row.Validator] {
				return errors.New("Reward without delegation")
			}

			if !decimal && !completion {
				owned[row.Validator] = true
			}

			value, err := chainDecimal(row.Amount)

			if err != nil {
				return err
			}

			total.Add(total, value)

			var amount string

			if decimal {
				amount, err = displayRewards(row.Amount)
			} else {
				amount, err = displayUnits(row.Amount)
			}

			if err != nil {
				return err
			}

			detail := amount + "\n" + row.Validator

			if completion {
				t, err := time.Parse(
					time.RFC3339Nano, row.Completion,
				)

				if err != nil {
					return errors.New("Invalid completion date")
				}

				detail += "\nCompletion: " +
					t.Local().Format("2006-01-02 15:04:05")
			}

			items = append(items, portfolioItem{
				Title:  name,
				Detail: detail,
			})
		}

		want, err := chainDecimal(expected)

		if err != nil || total.Cmp(want) != 0 {
			return errors.New("Staking total mismatch")
		}

		if len(rows) == 0 {
			items = append(items, portfolioItem{
				Title: "No entries",
			})
		}

		return nil
	}

	if err := addGroup(
		"Your delegations",
		s.Delegations, s.Delegated, false, false,
	); err != nil {
		return nil, "", err
	}

	if err := addGroup(
		"Rewards by validator",
		s.Rewards, s.RewardsTotal, true, false,
	); err != nil {
		return nil, "", err
	}

	if err := addGroup(
		"Unbonding entries",
		s.Unbonding, s.UnbondingTotal, false, true,
	); err != nil {
		return nil, "", err
	}

	items = append(items, portfolioItem{
		Title: "Network validators",
	})

	items = append(items, validators...)

	return items, fmt.Sprintf(
		"Staking snapshot | Block %d", height,
	), nil
}

func newPortfolioView(
	w fyne.Window,
	client *http.Client,
	target func() string,
	staking bool,
) fyne.CanvasObject {

	title := "Transaction history"
	description := "Recent indexed transfers - not a complete archive"

	if staking {
		title = "Staking"
		description = "Delegations, rewards and validators - read only"
	}

	account := widget.NewLabel("")
	account.Wrapping = fyne.TextWrapWord

	status := widget.NewLabel(
		"Press Refresh to load the selected dashboard address",
	)

	status.Wrapping = fyne.TextWrapWord

	rows := container.NewVBox()
	scroll := container.NewVScroll(rows)

	var refresh *widget.Button

	refresh = widget.NewButton("Refresh", func() {

		address := target()

		rows.Objects = nil
		rows.Refresh()

		account.SetText(address)

		if client == nil || !validSendAddress(address) {
			status.SetText("Select a valid wallet in the Wallet tab")
			return
		}

		refresh.Disable()
		status.SetText("Loading selected backend snapshot...")

		go func() {

			var items []portfolioItem
			var result string

			h, err := getHeight(client)

			if err == nil {

				var before uint64

				before, err = canonicalNumber(h)

				if err == nil {
					if staking {
						items, result, err = readStaking(
							client, address, before,
						)
					} else {
						items, result, err = readHistory(
							client, address, before,
						)
					}
				}
			}

			fyne.Do(func() {

				refresh.Enable()

				if err != nil {
					status.SetText(
						"Data unavailable: " + err.Error() +
							"\nWait a few seconds before refreshing.",
					)
					return
				}

				status.SetText(result)

				for _, item := range items {

					detail := widget.NewLabel(item.Detail)
					detail.Wrapping = fyne.TextWrapWord

					content := container.NewVBox(detail)

					if item.Hash != "" {

						hash := item.Hash

						content.Add(widget.NewButton(
							"Copy TXID",
							func() {
								w.Clipboard().SetContent(hash)
							},
						))
					}

					rows.Add(widget.NewCard(
						item.Title, "", content,
					))
				}

				rows.Refresh()
			})
		}()
	})

	refresh.Importance = widget.HighImportance

	header := container.NewVBox(
		heading(title, 24),
		widget.NewLabel(description),
		account,
		refresh,
		status,
		widget.NewSeparator(),
	)

	return container.NewBorder(
		header, nil, nil, nil, scroll,
	)
}
