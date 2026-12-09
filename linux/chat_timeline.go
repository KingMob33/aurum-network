package main

import (
	"sort"
	"time"
)

// Presentation only: do not modify encrypted storage or transport state.
// The engine exposes incoming/legacy history and the persistent outbox.
// Never deduplicate by text or time: two equal messages may be intentional.
type chatTimelineItem struct {
	Text      string
	Time      string
	Label     string
	Outgoing  bool
	sortTime  time.Time
	validTime bool
}

func chatDeliveryLabel(status string) string {
	switch status {
	case "pending":
		return "Pending"
	case "inflight":
		return "Sending"
	case "transmitted":
		return "✓ Transmitted (unconfirmed)"
	case "delivered":
		return "✓✓ Delivered"
	case "uncertain":
		return "Delivery uncertain"
	default:
		return "Unknown delivery status: " + status
	}
}

func chatTimeline(c linuxChatContact) []chatTimelineItem {
	items := make([]chatTimelineItem, 0, len(c.Messages)+len(c.Outbox))
	add := func(text, stamp, label string, outgoing bool) {
		t, err := time.Parse(time.RFC3339Nano, stamp)
		items = append(items, chatTimelineItem{Text: text, Time: stamp, Label: label, Outgoing: outgoing, sortTime: t, validTime: err == nil})
	}
	for _, m := range c.Messages {
		label, outgoing := chatDirectionLabel(m.Direction)
		add(m.Text, m.Time, label, outgoing)
	}
	for _, m := range c.Outbox {
		add(m.Text, m.Time, chatDeliveryLabel(m.Status), true)
	}
	// Compare absolute instants, not timestamp strings; preserve ties.
	// Malformed legacy dates are retained, after dated messages.
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.validTime != b.validTime {
			return a.validTime
		}
		if !a.validTime {
			return false
		}
		return a.sortTime.Before(b.sortTime)
	})
	return items
}
