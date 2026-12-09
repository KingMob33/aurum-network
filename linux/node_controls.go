package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
)

const managedNodeUnit = "aurum-linux-testnet2.service"

func managedNodeCommand(action string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	expected := filepath.Join(home, ".config", "systemd", "user", managedNodeUnit)
	// Reject a same-named unit from another location.
	cmd := exec.CommandContext(ctx, "/usr/bin/systemctl", "--user", "show", managedNodeUnit, "--property=FragmentPath", "--value")
	raw, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(raw)) != expected {
		return "", errors.New("Dedicated node service not installed or unexpected unit path")
	}
	var args []string
	switch action {
	case "start", "stop":
		if action == "start" {
			id, err := readLocalNodeIdentity()
			if err != nil {
				return "", err
			}
			if !validNodeIdentity(localNodeID) || id != localNodeID {
				return "", errors.New("Local identity changed or missing; restart wallet before starting node")
			}
		}
		args = []string{"--user", action, managedNodeUnit}
	case "status":
		args = []string{"--user", "show", managedNodeUnit, "--property=ActiveState", "--property=SubState", "--property=Result"}
	default:
		return "", errors.New("Invalid node service action")
	}
	raw, err = exec.CommandContext(ctx, "/usr/bin/systemctl", args...).CombinedOutput()
	if ctx.Err() != nil {
		return "", errors.New("Service command timed out. Check status before retrying.")
	}
	result := strings.TrimSpace(string(raw))
	if len(result) > 1200 {
		result = result[:1200]
	}
	if err != nil {
		return result, errors.New("Service command failed")
	}
	return result, nil
}

// The service can be active before the RPC listener is ready.
func describeLocalRPC(s statusResponse, now time.Time) (string, error) {
	r := s.Result
	if !validNodeIdentity(localNodeID) || r.NodeInfo.ID != localNodeID || r.NodeInfo.Network != chain || r.ValidatorInfo.VotingPower != "0" {
		return "", errors.New("Unexpected local node identity")
	}
	if r.SyncInfo.CatchingUp {
		return "RPC ready - synchronizing", nil
	}
	h, err := canonicalNumber(r.SyncInfo.Height)
	if err != nil || h == 0 {
		return "RPC ready - awaiting blocks", nil
	}
	age := now.Sub(r.SyncInfo.BlockTime)
	if age > 60*time.Second || age < -15*time.Second {
		return "RPC ready - stale or invalid block time", nil
	}
	return "RPC ready - synchronized", nil
}

func waitLocalRPC(wait time.Duration) (string, error) {
	deadline := time.Now().Add(wait)
	client := newLocalClient()
	defer client.CloseIdleConnections()
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return "RPC not ready", errors.New("Local RPC not ready; refresh status before retrying")
		}
		client.Timeout = 2 * time.Second
		if remaining < client.Timeout {
			client.Timeout = remaining
		}
		var s statusResponse
		if err := getJSON(client, "/status", &s); err == nil {
			return describeLocalRPC(s, time.Now())
		}
		if time.Until(deadline) <= 500*time.Millisecond {
			return "RPC not ready", errors.New("Local RPC not ready; refresh status before retrying")
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func newNodeControls(w fyne.Window, refreshNode func()) fyne.CanvasObject {
	status := widget.NewLabel("Dedicated local node service. Not started automatically at login.")
	status.Wrapping = fyne.TextWrapWord
	var start, stop, check *widget.Button
	busy := false
	run := func(action string) {
		if busy {
			return
		}
		busy = true
		start.Disable()
		stop.Disable()
		check.Disable()
		status.SetText("Node service: " + action + " in progress...")
		go func() {
			timeout := 20 * time.Second
			if action == "stop" {
				timeout = 140 * time.Second
			}
			text, err := managedNodeCommand(action, timeout)
			if err == nil && action != "status" {
				text, err = managedNodeCommand("status", 10*time.Second)
			}
			ready := ""
			refreshAfter := false
			if err == nil {
				// Do not confuse active service state with RPC readiness.
				if strings.Contains("\n"+text+"\n", "\nActiveState=active\n") {
					wait := 3 * time.Second
					if action == "start" {
						wait = 15 * time.Second
					}
					ready, err = waitLocalRPC(wait)
					refreshAfter = err == nil
				} else if strings.Contains("\n"+text+"\n", "\nActiveState=inactive\n") {
					ready = "Local service stopped"
					refreshAfter = true
				} else {
					ready = "Service not active; inspect service status"
				}
			}
			fyne.Do(func() {
				busy = false
				start.Enable()
				stop.Enable()
				check.Enable()
				if err != nil {
					status.SetText(err.Error() + "\n" + text + "\nCheck service status before retrying.")
					return
				}
				status.SetText(text + "\n" + ready)
				if refreshAfter && refreshNode != nil {
					refreshNode()
				}
			})
		}()
	}
	start = widget.NewButton("Start Node", func() { run("start") })
	start.Importance = widget.HighImportance
	stop = widget.NewButton("Stop Node", func() {
		if busy {
			return
		}
		dialog.ShowConfirm("Stop local full node", "Local blockchain reads and transactions will be unavailable. Finish any pending operation first. Stop the dedicated Linux node?", func(ok bool) {
			if ok {
				run("stop")
			}
		}, w)
	})
	check = widget.NewButton("Check service status", func() { run("status") })
	return container.NewVBox(heading("Local node control", 18), container.NewGridWithColumns(2, start, stop), check, status)
}
