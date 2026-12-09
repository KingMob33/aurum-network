package main

import (
	"fmt"
	"image/color"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
)

var desktopRail = color.NRGBA{R: 13, G: 15, B: 18, A: 255}
var desktopMuted = color.NRGBA{R: 164, G: 171, B: 181, A: 255}
var desktopGreen = color.NRGBA{R: 99, G: 179, B: 133, A: 255}
var desktopBlue = color.NRGBA{R: 105, G: 154, B: 212, A: 255}

func desktopCard(caption string, body fyne.CanvasObject) *fyne.Container {
	label := canvas.NewText(caption, desktopMuted)
	label.TextSize = 12
	return container.NewStack(canvas.NewRectangle(panel), container.NewPadded(container.NewVBox(label, body)))
}

// Original AURUM hexagon, redrawn natively (no Windows font dependency).
func desktopMark() fyne.CanvasObject {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="48" height="48" viewBox="0 0 48 48"><path d="M24 3 L43 13 L43 35 L24 45 L5 35 L5 13 Z" fill="none" stroke="#DCBC71" stroke-width="2"/></svg>`
	mark := canvas.NewImageFromResource(fyne.NewStaticResource("aurum-hex.svg", []byte(svg)))
	mark.SetMinSize(fyne.NewSize(46, 46))
	mark.FillMode = canvas.ImageFillContain
	text := heading("Au", 16)
	text.Alignment = fyne.TextAlignCenter
	return container.NewStack(mark, container.NewCenter(text))
}

var desktopGlyphs = map[string]string{
	"Wallet":     `M3 10 L12 3 L21 10 V21 H15 V14 H9 V21 H3 Z`,
	"Receive":    `M12 3 V16 M6 10 L12 16 L18 10 M4 17 V21 H20 V17`,
	"Send":       `M3 11 L21 3 L13 21 L10 14 Z M10 14 L21 3`,
	"Accounts":   `M16 7 A4 4 0 1 1 8 7 A4 4 0 1 1 16 7 M4 21 V19 A8 8 0 0 1 20 19 V21`,
	"Tokenomics": `M12 3 A9 9 0 1 0 21 12 H12 Z M15 3 V9 H21`,
	"Staking":    `M4 21 V12 H8 V21 M10 21 V7 H14 V21 M16 21 V3 H20 V21`,
	"Chat":       `M3 4 H21 V16 H10 L5 21 V16 H3 Z M7 9 H17 M7 12 H14`,
	"History":    `M3 12 A9 9 0 1 0 6 5 M3 4 V11 H10 M12 7 V12 L16 15`,
	"Nodes":      `M4 3 H20 V9 H4 Z M4 15 H20 V21 H4 Z M7 6 H8 M7 18 H8 M12 9 V15`,
	"Settings":   `M4 6 H20 M4 12 H20 M4 18 H20 M8 3 V9 M16 9 V15 M10 15 V21`,
}

func desktopIcon(name string, active bool) fyne.Resource {
	stroke := "#DCBC71"
	if active {
		stroke = "#191610"
	}
	path := desktopGlyphs[name]
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="%s" fill="none" stroke="%s" stroke-width="1.6" stroke-linejoin="round" stroke-linecap="round"/></svg>`, path, stroke)
	return fyne.NewStaticResource(fmt.Sprintf("aurum-%s-%t.svg", name, active), []byte(svg))
}

// Keep existing page objects alive. Navigation never rebuilds a chat session,
// wallet manager or a pending-transaction view.
func newDesktopShell(pages []*container.TabItem, mode string) (fyne.CanvasObject, func() string, func(string)) {
	active := ""
	pageTitle := heading("DASHBOARD", 22)
	content := container.NewStack()
	buttons := map[string]*widget.Button{}
	byName := map[string]fyne.CanvasObject{}
	display := func(name string) string {
		if name == "Wallet" {
			return "Dashboard"
		}
		if name == "Chat" {
			return "Chat P2P"
		}
		return name
	}
	selectPage := func(name string) {
		page, ok := byName[name]
		if !ok {
			return
		}
		if active == name {
			return
		}
		active = name
		pageTitle.Text = strings.ToUpper(display(name))
		pageTitle.Refresh()
		content.Objects = []fyne.CanvasObject{page}
		content.Refresh()
		for n, b := range buttons {
			b.Importance = widget.LowImportance
			if n == name {
				b.Importance = widget.HighImportance
			}
			b.SetIcon(desktopIcon(n, n == name))
			b.Refresh()
		}
	}
	nav := container.NewVBox()
	for _, p := range pages {
		name := p.Text
		byName[name] = p.Content
		b := widget.NewButtonWithIcon(display(name), desktopIcon(name, false), func() { selectPage(name) })
		b.Alignment = widget.ButtonAlignLeading
		b.Importance = widget.LowImportance
		buttons[name] = b
		nav.Add(b)
	}
	brandText := container.NewVBox(heading("AURUM", 20), canvas.NewText("DESKTOP / LINUX", desktopMuted))
	brand := container.NewBorder(nil, nil, desktopMark(), nil, brandText)
	backend := "API MODE"
	if mode == "local" {
		backend = "FULL NODE MODE"
	}
	backendLabel := widget.NewLabel(backend + "\nSee Nodes for live status")
	backendLabel.Wrapping = fyne.TextWrapWord
	railBottom := container.NewVBox(widget.NewSeparator(), backendLabel, heading("TESTNET 2", 13))
	railSize := canvas.NewRectangle(color.Transparent)
	railSize.SetMinSize(fyne.NewSize(180, 1))
	rail := container.NewStack(canvas.NewRectangle(desktopRail), railSize, container.NewPadded(container.NewBorder(brand, railBottom, nil, nil, container.NewVScroll(nav))))
	header := container.NewVBox(pageTitle, canvas.NewText("BEYOND INTERNET  •  Linux Preview LIN-017A1", desktopMuted), widget.NewSeparator())
	footer := widget.NewLabel("TESTNET ONLY  •  Local signing  •  No real funds")
	// A scroll boundary prevents wide legacy forms from enlarging the window.
	// Individual tables keep their own scrollbars and selection state.
	center := container.NewPadded(container.NewBorder(header, footer, nil, nil, container.NewScroll(content)))
	shell := container.NewBorder(nil, nil, rail, nil, center)
	if len(pages) > 0 {
		selectPage(pages[0].Text)
	}
	return shell, func() string { return active }, selectPage
}

type desktopAllocationLayout struct{ values [3]uint64 }

func (l *desktopAllocationLayout) MinSize(_ []fyne.CanvasObject) fyne.Size {
	return fyne.NewSize(100, 12)
}
func (l *desktopAllocationLayout) Layout(objects []fyne.CanvasObject, size fyne.Size) {
	if len(objects) != 4 {
		return
	}
	objects[0].Move(fyne.NewPos(0, 0))
	objects[0].Resize(size)
	sum := l.values[0] + l.values[1] + l.values[2]
	var x float32
	for i, n := range l.values {
		width := float32(0)
		if sum > 0 {
			width = size.Width * float32(float64(n)/float64(sum))
		}
		objects[i+1].Move(fyne.NewPos(x, 0))
		objects[i+1].Resize(fyne.NewSize(width, size.Height))
		x += width
	}
}
func newDesktopAllocation() (*fyne.Container, func([3]uint64)) {
	l := &desktopAllocationLayout{}
	strip := container.New(l, canvas.NewRectangle(color.NRGBA{R: 41, G: 45, B: 52, A: 255}), canvas.NewRectangle(gold), canvas.NewRectangle(desktopGreen), canvas.NewRectangle(desktopBlue))
	return strip, func(v [3]uint64) { l.values = v; l.Layout(strip.Objects, strip.Size()); strip.Refresh() }
}
