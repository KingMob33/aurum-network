package main

import (
	"strings"
	"testing"
)

func TestChatPresentationDirection(t *testing.T) {
	if s, out := chatDirectionLabel("in"); s != "Received" || out {
		t.Fatal("incoming direction")
	}
	if s, out := chatDirectionLabel("out"); s != "Sent" || !out {
		t.Fatal("outgoing direction")
	}
	if _, out := chatDirectionLabel("unknown"); out {
		t.Fatal("unknown direction must not be shown as sent")
	}
}
func TestChatPresentationContact(t *testing.T) {
	c := linuxChatContact{Alias: "Example", Connected: true, DeviceChanged: true}
	if !strings.Contains(chatContactCaption(c), "Verify device") {
		t.Fatal("device change must take priority")
	}
	c.DeviceChanged = false
	c.Expired = true
	if !strings.Contains(chatContactCaption(c), "Expired") {
		t.Fatal("expired status must take priority")
	}
	c.Expired = false
	c.Connected = false
	if !strings.Contains(chatContactCaption(c), "Offline") {
		t.Fatal("offline status")
	}
}
func TestChatPresentationTime(t *testing.T) {
	if chatTimeLabel("unknown") != "unknown" {
		t.Fatal("invented date")
	}
	if !strings.Contains(chatTimeLabel("2026-12-07T20:55:11.521050339Z"), "2026") {
		t.Fatal("timestamp conversion")
	}
}
