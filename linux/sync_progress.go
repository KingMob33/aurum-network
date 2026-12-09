package main

import (
	"errors"
	"fmt"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
	"time"
)

// This ratio is relative to the sampled public node, not a consensus proof.
func syncRatio(local, reference uint64) (float64, uint64) {
	if reference == 0 {
		return 0, 0
	}
	if local >= reference {
		return 1, 0
	}
	return float64(local) / float64(reference), reference - local
}
func syncStatus(s statusResponse, expected string, now time.Time) (uint64, time.Duration, error) {
	r := s.Result
	if !validNodeIdentity(expected) || r.NodeInfo.Network != chain || r.NodeInfo.ID != expected || r.ValidatorInfo.VotingPower != "0" {
		return 0, 0, errors.New("Unexpected node identity")
	}
	h, e := canonicalNumber(r.SyncInfo.Height)
	if e != nil || h == 0 || r.SyncInfo.BlockTime.IsZero() {
		return 0, 0, errors.New("Invalid block status")
	}
	age := now.Sub(r.SyncInfo.BlockTime)
	if age < -15*time.Second {
		return 0, 0, errors.New("Block time is in the future")
	}
	return h, age, nil
}

type syncSample struct {
	local, reference                uint64
	localAge                        time.Duration
	peers                           string
	localTime                       time.Time
	catching                        bool
	localErr, referenceErr, peerErr error
}

func readSyncSample() syncSample {
	var out syncSample
	lc := newLocalClient()
	defer lc.CloseIdleConnections()
	lc.Timeout = 4 * time.Second
	var s statusResponse
	if e := getJSON(lc, "/status", &s); e != nil {
		out.localErr = errors.New("Local RPC unavailable")
		return out
	}
	out.local, out.localAge, out.localErr = syncStatus(s, localNodeID, time.Now())
	if out.localErr != nil {
		return out
	}
	out.localTime = s.Result.SyncInfo.BlockTime
	out.catching = s.Result.SyncInfo.CatchingUp
	var net struct {
		Result struct {
			Peers string `json:"n_peers"`
		} `json:"result"`
	}
	if e := getJSON(lc, "/net_info", &net); e != nil {
		out.peerErr = errors.New("Peer count unavailable")
	} else if _, e := canonicalNumber(net.Result.Peers); e != nil {
		out.peerErr = e
	} else {
		out.peers = net.Result.Peers
	}
	rc, e := newClient()
	if e != nil {
		out.referenceErr = e
		return out
	}
	defer rc.CloseIdleConnections()
	rc.Timeout = 4 * time.Second
	var remote statusResponse
	if e = getJSON(rc, "/status", &remote); e != nil {
		out.referenceErr = errors.New("Public reference unavailable")
		return out
	}
	var age time.Duration
	out.reference, age, out.referenceErr = syncStatus(remote, nodeID, time.Now())
	if out.referenceErr == nil && (remote.Result.SyncInfo.CatchingUp || age > 60*time.Second) {
		out.referenceErr = errors.New("Public reference is not fresh")
	}
	return out
}
func newSyncProgress() (fyne.CanvasObject, func()) {
	local := heading("—", 22)
	reference := heading("—", 22)
	remaining := widget.NewLabel("—")
	peers := widget.NewLabel("—")
	last := widget.NewLabel("—")
	age := widget.NewLabel("—")
	state := widget.NewLabel("Refresh to check synchronization.")
	state.Wrapping = fyne.TextWrapWord
	note := widget.NewLabel("Progress uses the pinned public HTTPS status endpoint only (no wallet address). Wallet data and transactions remain on the selected backend.")
	note.Wrapping = fyne.TextWrapWord
	progress := widget.NewProgressBar()
	progress.Min = 0
	progress.Max = 1
	percent := "—"
	progress.TextFormatter = func() string { return percent }
	var button *widget.Button
	busy := false
	refresh := func() {
		if busy {
			return
		}
		busy = true
		button.Disable()
		go func() {
			s := readSyncSample()
			fyne.Do(func() {
				busy = false
				button.Enable()
				local.Text = "—"
				reference.Text = "—"
				remaining.SetText("—")
				peers.SetText("—")
				last.SetText("—")
				age.SetText("—")
				percent = "—"
				progress.SetValue(0)
				defer local.Refresh()
				defer reference.Refresh()
				if s.localErr != nil {
					state.SetText(s.localErr.Error())
					return
				}
				local.Text = fmt.Sprint(s.local)
				last.SetText(s.localTime.Local().Format("2006-01-02 15:04:05"))
				age.SetText(s.localAge.Round(time.Second).String())
				if s.peerErr == nil {
					peers.SetText(s.peers)
				}
				if s.referenceErr != nil {
					state.SetText("Progress unverified: " + s.referenceErr.Error() + ". Local timestamp still shown.")
					return
				}
				reference.Text = fmt.Sprint(s.reference)
				ratio, left := syncRatio(s.local, s.reference)
				remaining.SetText(fmt.Sprint(left))
				percent = fmt.Sprintf("%.2f%%", ratio*100)
				if left > 0 && percent == "100.00%" {
					percent = ">99.99%"
				}
				progress.SetValue(ratio)
				switch {
				case s.catching || s.localAge > 60*time.Second || left > 0:
					state.SetText("Recovering blocks / catching up. Readiness still requires a fresh local block.")
				case s.peerErr != nil || s.peers == "0":
					state.SetText("At sampled height, but peer connectivity is unverified.")
				case s.local > s.reference:
					state.SetText("Local node is ahead of the sampled reference; block timestamp is fresh.")
				default:
					state.SetText("At sampled network height; local block timestamp is fresh.")
				}
			})
		}()
	}
	button = widget.NewButton("Refresh synchronization", refresh)
	button.Importance = widget.HighImportance
	return container.NewVBox(heading("Blockchain synchronization", 20), progress,
		container.NewGridWithColumns(2, desktopCard("LOCAL HEIGHT", local), desktopCard("PUBLIC REFERENCE", reference)),
		container.NewGridWithColumns(2, desktopCard("REMAINING BLOCKS", remaining), desktopCard("CONNECTED PEERS", peers)),
		desktopCard("LATEST LOCAL BLOCK", last), desktopCard("LOCAL BLOCK AGE AT CHECK", age), state, button, note), refresh
}
