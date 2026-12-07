package engine

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/libp2p/go-libp2p/core/network"
	"io"
	"os"
	"path/filepath"
	"time"
)

const outboxInFlight = "inflight"
const outboxDelivered = "delivered"
const inboxMagic = "AURUMR1\x00"
const receiptLimit = 16384 // Fail closed at limit; never silently forget deduplication IDs.

type receiptFrame struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
	Text string `json:"text,omitempty"`
}

func validReceiptID(id string) bool {
	b, e := hex.DecodeString(id)
	return e == nil && len(b) == 16 && hex.EncodeToString(b) == id
}
func parseReceiptFrame(raw []byte) (receiptFrame, error) {
	var f receiptFrame
	if json.Unmarshal(raw, &f) != nil || !validReceiptID(f.ID) || (f.Kind != "message" && f.Kind != "ack") || (f.Kind == "message" && !validQueuedText(f.Text)) || (f.Kind == "ack" && f.Text != "") {
		return f, errors.New("invalid reliable frame")
	}
	return f, nil
}

// Both ID and text are committed in one authenticated transaction before ACK.
// Recent text is capped; hash tombstones survive history clearing and restart.
type receiptState struct {
	Seen   map[string]string `json:"seen"`
	Recent []Message         `json:"recent"`
}
type Inbox struct {
	history *History
	wallet  string
	state   receiptState
}

func (q *Inbox) path() string { return filepath.Join(q.history.dir, digest(q.wallet)+".ari") }
func (q *Inbox) aad() []byte  { return []byte(inboxMagic + q.history.scope + "\x00" + q.wallet) }
func openInbox(h *History, wallet string) (*Inbox, error) {
	q := &Inbox{history: h, wallet: wallet, state: receiptState{Seen: map[string]string{}}}
	raw, e := boundedRead(q.path(), historyMaxFile)
	if errors.Is(e, os.ErrNotExist) {
		return q, nil
	}
	if e != nil {
		return nil, e
	}
	n := h.aead.NonceSize()
	off := len(inboxMagic)
	if len(raw) < off+n+h.aead.Overhead() || string(raw[:off]) != inboxMagic {
		return nil, errors.New("invalid inbox")
	}
	plain, e := h.aead.Open(nil, raw[off:off+n], raw[off+n:], q.aad())
	if e != nil {
		return nil, e
	}
	if json.Unmarshal(plain, &q.state) != nil || q.state.Seen == nil || len(q.state.Seen) > receiptLimit || len(q.state.Recent) > historyLimit {
		return nil, errors.New("invalid inbox state")
	}
	for id, hash := range q.state.Seen {
		b, e := hex.DecodeString(hash)
		if !validReceiptID(id) || e != nil || len(b) != 32 {
			return nil, errors.New("invalid receipt ledger")
		}
	}
	for _, m := range q.state.Recent {
		if m.Direction != "in" || !validQueuedText(m.Text) {
			return nil, errors.New("invalid inbox message")
		}
		if _, e := time.Parse(time.RFC3339Nano, m.Time); e != nil {
			return nil, e
		}
	}
	return q, nil
}
func (q *Inbox) commit(next receiptState) error {
	plain, e := json.Marshal(next)
	if e != nil {
		return e
	}
	nonce := make([]byte, q.history.aead.NonceSize())
	if _, e = rand.Read(nonce); e != nil {
		return e
	}
	raw := append([]byte(inboxMagic), nonce...)
	raw = q.history.aead.Seal(raw, nonce, plain, q.aad())
	if len(raw) > historyMaxFile {
		return errors.New("inbox full")
	}
	if e = atomicHistoryWrite(q.path(), raw, q.history.replace); e != nil {
		return e
	}
	q.state = next
	return nil
}
func (q *Inbox) accept(id, text string) error {
	if !validReceiptID(id) || !validQueuedText(text) {
		return errors.New("invalid message")
	}
	hash := digest(text)
	if old, ok := q.state.Seen[id]; ok {
		if old != hash {
			return errors.New("message ID collision")
		}
		return nil
	}
	if len(q.state.Seen) >= receiptLimit {
		return errors.New("receipt ledger full; cannot safely accept new message")
	}
	next := receiptState{Seen: make(map[string]string, len(q.state.Seen)+1), Recent: append([]Message(nil), q.state.Recent...)}
	for k, v := range q.state.Seen {
		next.Seen[k] = v
	}
	next.Seen[id] = hash
	next.Recent = append(next.Recent, Message{"in", text, time.Now().UTC().Format(time.RFC3339Nano)})
	if len(next.Recent) > historyLimit {
		next.Recent = next.Recent[len(next.Recent)-historyLimit:]
	}
	return q.commit(next)
}
func (q *Inbox) clear() error { return q.commit(receiptState{Seen: q.state.Seen}) }
func (q *Outbox) reliableIndex() int {
	for i, m := range q.records {
		if m.Status == outboxInFlight {
			return i
		}
	}
	return q.pendingIndex()
}
func (q *Outbox) prepareReliable() (receiptFrame, error) {
	i := q.reliableIndex()
	if i < 0 {
		return receiptFrame{}, errors.New("no pending message")
	}
	m := q.records[i]
	if m.Status == outboxPending {
		next := append([]QueuedMessage(nil), q.records...)
		next[i].Status = outboxInFlight
		if e := q.commit(next); e != nil {
			return receiptFrame{}, e
		}
	}
	return receiptFrame{Kind: "message", ID: m.ID, Text: m.Text}, nil
}
func (q *Outbox) acknowledge(id string) error {
	for i, m := range q.records {
		if m.ID != id {
			continue
		}
		if m.Status == outboxDelivered {
			return nil
		}
		if m.Status != outboxInFlight {
			return errors.New("unexpected ACK")
		}
		next := append([]QueuedMessage(nil), q.records...)
		next[i].Status = outboxDelivered
		return q.commit(next)
	}
	// Duplicate ACK after clear/retention is harmless and cannot mark another ID.
	return nil
}
func writeReceiptFrame(s network.Stream, f receiptFrame) error {
	raw, e := json.Marshal(f)
	if e != nil {
		return e
	}
	if e = s.SetWriteDeadline(time.Now().Add(5 * time.Second)); e != nil {
		return e
	}
	frame := string(raw) + "\n"
	n, e := io.WriteString(s, frame)
	if e == nil && n != len(frame) {
		e = io.ErrShortWrite
	}
	return e
}

// Caller holds Contact.mu, which also serializes all writes to this stream.
func (c *Contact) handleReceipt(raw []byte, s network.Stream) error {
	f, e := parseReceiptFrame(raw)
	if e != nil {
		return e
	}
	if f.Kind == "ack" {
		if c.outbox == nil {
			return errors.New("outbox unavailable")
		}
		e = c.outbox.acknowledge(f.ID)
		if e == nil {
			c.retryAt = time.Time{}
			c.outboxError = false
		}
		return e
	}
	if c.inbox == nil {
		return errors.New("inbox unavailable")
	}
	if e = c.inbox.accept(f.ID, f.Text); e != nil {
		return e
	}
	return writeReceiptFrame(s, receiptFrame{Kind: "ack", ID: f.ID})
}
func (c *Contact) visibleMessages() []Message {
	m := append([]Message(nil), c.messages...)
	if c.inbox != nil {
		m = append(m, c.inbox.state.Recent...)
	}
	return m
}
func (c *Contact) readyToFlush() bool {
	return c.outbox != nil && ((c.reliable && c.outbox.reliableIndex() >= 0 && !time.Now().Before(c.retryAt)) || (!c.reliable && c.outbox.pendingIndex() >= 0))
}
