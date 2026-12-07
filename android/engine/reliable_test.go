package engine

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"testing"
)

func TestReliableDeliveryDurableAndDeduplicated(t *testing.T) {
	h := receiptTestHistory(t)
	q, e := openOutbox(h, "peer")
	if e != nil {
		t.Fatal(e)
	}
	if e = q.enqueue("private reliable message"); e != nil {
		t.Fatal(e)
	}
	id := q.records[0].ID
	if e = q.acknowledge(id); e == nil {
		t.Fatal("ACK accepted before attempt")
	}
	f, e := q.prepareReliable()
	if e != nil || f.ID != id || q.records[0].Status != outboxInFlight {
		t.Fatal("prepare", e)
	}
	q, e = openOutbox(h, "peer")
	if e != nil {
		t.Fatal(e)
	}
	retry, e := q.prepareReliable()
	if e != nil || retry != f {
		t.Fatal("retry changed frame", e)
	}
	if q.pendingIndex() != -1 {
		t.Fatal("inflight leaked to legacy path")
	}
	in, e := openInbox(h, "peer")
	if e != nil {
		t.Fatal(e)
	}
	if e = in.accept(f.ID, f.Text); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(in.path())
	if e != nil || bytes.Contains(raw, []byte(f.Text)) {
		t.Fatal("inbox plaintext or read failure", e)
	}
	in, e = openInbox(h, "peer")
	if e != nil {
		t.Fatal(e)
	}
	if e = in.accept(f.ID, f.Text); e != nil || len(in.state.Recent) != 1 {
		t.Fatal("duplicate or lost message", e)
	}
	if e = in.accept(f.ID, "changed payload"); e == nil {
		t.Fatal("collision accepted")
	}
	if e = q.acknowledge(f.ID); e != nil {
		t.Fatal(e)
	}
	q, e = openOutbox(h, "peer")
	if e != nil || q.records[0].Status != outboxDelivered || q.unresolved() {
		t.Fatal("ACK not durable", e)
	}
	if e = q.acknowledge(f.ID); e != nil {
		t.Fatal("duplicate ACK rejected", e)
	}
	if e = in.clear(); e != nil {
		t.Fatal(e)
	}
	in, e = openInbox(h, "peer")
	if e != nil {
		t.Fatal(e)
	}
	if e = in.accept(f.ID, f.Text); e != nil || len(in.state.Recent) != 0 {
		t.Fatal("cleared message resurrected", e)
	}
	raw[len(raw)-1] ^= 1
	if e = os.WriteFile(in.path(), raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = openInbox(h, "peer"); e == nil {
		t.Fatal("tampered inbox accepted")
	}
}
func TestReliableDiskFailure(t *testing.T) {
	h := receiptTestHistory(t)
	q, e := openOutbox(h, "peer")
	if e != nil {
		t.Fatal(e)
	}
	if e = q.enqueue("payload"); e != nil {
		t.Fatal(e)
	}
	in, e := openInbox(h, "peer")
	if e != nil {
		t.Fatal(e)
	}
	replace := h.replace
	h.replace = func(string, string) error { return errors.New("disk failure") }
	if _, e = q.prepareReliable(); e == nil || q.records[0].Status != outboxPending {
		t.Fatal("failed commit accepted")
	}
	if e = in.accept(q.records[0].ID, q.records[0].Text); e == nil || len(in.state.Seen) != 0 {
		t.Fatal("failed incoming commit accepted")
	}
	h.replace = replace
	f, e := q.prepareReliable()
	if e != nil {
		t.Fatal(e)
	}
	h.replace = func(string, string) error { return errors.New("disk failure") }
	if e = q.acknowledge(f.ID); e == nil || q.records[0].Status != outboxInFlight {
		t.Fatal("false delivery")
	}
}
func TestReceiptFrameValidation(t *testing.T) {
	for _, bad := range []string{`"legacy"`, `{"kind":"ack","id":"bad"}`, `{"kind":"ack","id":"00000000000000000000000000000000","text":"payload"}`, `{"kind":"message","id":"00000000000000000000000000000000"}`, `{"kind":"read","id":"00000000000000000000000000000000"}`} {
		if _, e := parseReceiptFrame([]byte(bad)); e == nil {
			t.Fatal("accepted invalid frame", bad)
		}
	}
}

func receiptTestHistory(t *testing.T) *History {
	t.Helper()
	h, e := newChatHistory(t.TempDir(), "scope", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if e != nil {
		t.Fatal(e)
	}
	return receiptStorage(h)
}
