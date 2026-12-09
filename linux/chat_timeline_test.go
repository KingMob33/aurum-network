package main

import "testing"

func TestChatTimelineChronological(t *testing.T) {
	c := linuxChatContact{
		Messages: []linuxChatMessage{
			{Direction: "in", Text: "reply", Time: "2026-12-08T23:00:03+01:00"},
			{Direction: "in", Text: "hello", Time: "2026-12-08T22:00:01Z"},
		},
		Outbox: []linuxQueuedMessage{
			{ID: "a", Text: "answer", Time: "2026-12-08T22:00:02Z", Status: "delivered"},
			{ID: "b", Text: "again", Time: "2026-12-08T22:00:04Z", Status: "pending"},
		},
	}
	got := chatTimeline(c)
	want := []string{"hello", "answer", "reply", "again"}
	if len(got) != len(want) {
		t.Fatalf("length %d", len(got))
	}
	for i, v := range want {
		if got[i].Text != v || got[i].Outgoing != (i%2 == 1) {
			t.Fatalf("row %d: %+v", i, got[i])
		}
	}
	if got[1].Label != "✓✓ Delivered" || got[3].Label != "Pending" {
		t.Fatal("incorrect delivery status")
	}
	if c.Messages[0].Text != "reply" || c.Outbox[0].ID != "a" {
		t.Fatal("source mutated")
	}
}

func TestChatTimelinePreservesRepeatedMessages(t *testing.T) {
	stamp := "2026-12-08T22:00:01Z"
	c := linuxChatContact{Messages: []linuxChatMessage{{Direction: "in", Text: "ok", Time: stamp}, {Direction: "out", Text: "legacy", Time: "unknown"}}, Outbox: []linuxQueuedMessage{{ID: "a", Text: "ok", Time: stamp, Status: "delivered"}, {ID: "b", Text: "ok", Time: stamp, Status: "uncertain"}}}
	got := chatTimeline(c)
	if len(got) != 4 || got[0].Outgoing || !got[1].Outgoing || !got[2].Outgoing || got[3].Text != "legacy" || got[3].Time != "unknown" {
		t.Fatalf("messages lost or reordered incorrectly: %+v", got)
	}
	if got[2].Label != "Delivery uncertain" {
		t.Fatal("uncertain delivery misrepresented")
	}
}

func TestChatTimelineDeliveryLabels(t *testing.T) {
	expected := map[string]string{"pending": "Pending", "inflight": "Sending", "transmitted": "✓ Transmitted (unconfirmed)", "delivered": "✓✓ Delivered", "uncertain": "Delivery uncertain", "unexpected": "Unknown delivery status: unexpected"}
	for status, want := range expected {
		if got := chatDeliveryLabel(status); got != want {
			t.Fatalf("%s: %s", status, got)
		}
	}
	if len(chatTimeline(linuxChatContact{})) != 0 {
		t.Fatal("unexpected empty timeline")
	}
}
