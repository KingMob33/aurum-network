package main

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
	"image/color"
	"strings"
	"time"
)

func chatTimeLabel(raw string) string {
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return raw
	}
	return t.Local().Format("02 Jan 2006 15:04:05")
}
func chatDirectionLabel(direction string) (string, bool) {
	switch strings.ToLower(direction) {
	case "in", "incoming", "received":
		return "Received", false
	case "out", "outgoing", "sent":
		return "Sent", true
	default:
		return "Message (" + direction + ")", false
	}
}
func chatContactCaption(c linuxChatContact) string {
	name := c.Alias
	if name == "" {
		name = c.Wallet
	}
	switch {
	case c.DeviceChanged:
		return name + " · Verify device"
	case c.Expired:
		return name + " · Expired"
	case c.HistoryError || c.OutboxError:
		return name + " · Storage error"
	case c.Connected:
		return name + " · Connected"
	default:
		return name + " · Offline / connecting"
	}
}

// Render plain text only. Status comes from the engine, not from a guess
// based on whether the transport happens to be connected right now.
func chatBubble(label, stamp, body string, outgoing bool) fyne.CanvasObject {
	bg := panel
	if outgoing {
		bg = color.NRGBA{R: 58, G: 49, B: 32, A: 255}
	}
	meta := chatTimeLabel(stamp)
	if label != "Received" {
		meta += "  ·  " + label
	}
	footer := widget.NewLabel(meta)
	footer.Alignment = fyne.TextAlignTrailing
	footer.Wrapping = fyne.TextWrapBreak
	text := widget.NewLabel(body)
	text.Wrapping = fyne.TextWrapBreak
	bubble := container.NewStack(canvas.NewRectangle(bg), container.NewPadded(container.NewVBox(text, footer)))
	space := canvas.NewRectangle(color.Transparent)
	space.SetMinSize(fyne.NewSize(56, 1))
	if outgoing {
		return container.NewBorder(nil, nil, space, nil, bubble)
	}
	return container.NewBorder(nil, nil, nil, space, bubble)
}
