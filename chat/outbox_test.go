package main

import (
	"bytes"
	"errors"
	"os"
	"testing"
)

func TestOutboxPersistenceAndTransmission(t *testing.T) {
	dir := t.TempDir()
	h, err := openHistory(dir, "scope-A", testProtect, testUnprotect, os.Rename)
	if err != nil {
		t.Fatal(err)
	}
	q, err := openOutbox(h, "wallet-A")
	if err != nil {
		t.Fatal(err)
	}
	if err = q.enqueue("private queued payload"); err != nil {
		t.Fatal(err)
	}
	if err = q.enqueue("second queued payload"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(q.path())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("private queued payload")) {
		t.Fatal("plaintext stored")
	}
	h, err = openHistory(dir, "scope-A", testProtect, testUnprotect, os.Rename)
	if err != nil {
		t.Fatal(err)
	}
	q, err = openOutbox(h, "wallet-A")
	if err != nil || len(q.records) != 2 || q.records[0].Status != outboxPending {
		t.Fatalf("reload: %v", err)
	}
	if err = q.transmitOne(func(text string) error {
		if text != "private queued payload" {
			t.Fatal("wrong order")
		}
		stored, e := openOutbox(h, "wallet-A")
		if e != nil || stored.records[0].Status != outboxUncertain {
			t.Fatal("write attempted without durable uncertainty")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if q.records[0].Status != outboxTransmitted || q.pendingIndex() != 1 {
		t.Fatal("wrong transition")
	}
	if err = q.transmitOne(func(string) error { return errors.New("connection lost") }); err == nil {
		t.Fatal("write failure ignored")
	}
	q, err = openOutbox(h, "wallet-A")
	if err != nil || q.records[1].Status != outboxUncertain || q.pendingIndex() != -1 {
		t.Fatal("uncertainty lost at restart")
	}
	if err = q.transmitOne(func(string) error { t.Fatal("ambiguous message retried"); return nil }); err != nil {
		t.Fatal(err)
	}
	if !q.unresolved() {
		t.Fatal("uncertain record not protected")
	}
	if err = q.discard(q.records[0].ID); err == nil {
		t.Fatal("transmitted record discarded")
	}
	if err = q.discard(q.records[1].ID); err != nil || q.unresolved() {
		t.Fatal("explicit discard failed")
	}
	if err = os.WriteFile(filepathForOutboxTest(h, "wallet-B"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = openOutbox(h, "wallet-B"); err == nil {
		t.Fatal("cross-wallet accepted")
	}
	raw[len(raw)-1] ^= 1
	if err = os.WriteFile(q.path(), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = openOutbox(h, "wallet-A"); err == nil {
		t.Fatal("tampering accepted")
	}
}
func filepathForOutboxTest(h *History, wallet string) string {
	return (&Outbox{history: h, wallet: wallet}).path()
}
func TestOutboxWriteFailure(t *testing.T) {
	h, err := openHistory(t.TempDir(), "scope", testProtect, testUnprotect, os.Rename)
	if err != nil {
		t.Fatal(err)
	}
	q, err := openOutbox(h, "wallet")
	if err != nil {
		t.Fatal(err)
	}
	h.replace = func(string, string) error { return errors.New("disk failure") }
	if err = q.enqueue("not accepted"); err == nil || len(q.records) != 0 {
		t.Fatal("failed enqueue accepted")
	}
	h.replace = os.Rename
	if err = q.enqueue("pending"); err != nil {
		t.Fatal(err)
	}
	h.replace = func(string, string) error { return errors.New("disk failure") }
	if err = q.transmitOne(func(string) error { t.Fatal("sent despite disk failure"); return nil }); err == nil || q.pendingIndex() != 0 {
		t.Fatal("pending lost")
	}
	h.replace = os.Rename
	if err = q.transmitOne(func(string) error {
		h.replace = func(string, string) error { return errors.New("disk failure") }
		return nil
	}); err == nil {
		t.Fatal("final commit failure ignored")
	}
	if q.records[0].Status != outboxUncertain {
		t.Fatal("uncertainty lost")
	}
	q, err = openOutbox(h, "wallet")
	if err != nil || q.records[0].Status != outboxUncertain {
		t.Fatal("uncertainty not durable")
	}
}
func TestOutboxFullPreservesPending(t *testing.T) {
	h, err := openHistory(t.TempDir(), "scope", testProtect, testUnprotect, os.Rename)
	if err != nil {
		t.Fatal(err)
	}
	q, err := openOutbox(h, "wallet")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < outboxLimit; i++ {
		q.records = append(q.records, QueuedMessage{Status: outboxPending})
	}
	if err = q.enqueue("new"); err == nil || len(q.records) != outboxLimit {
		t.Fatal("pending silently evicted")
	}
}
