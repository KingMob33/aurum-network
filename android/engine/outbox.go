package engine

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const outboxMagic = "AURUMQ1\x00"
const outboxLimit = 200
const outboxPending = "pending"
const outboxUncertain = "uncertain"
const outboxTransmitted = "transmitted"

type QueuedMessage struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Time   string `json:"time"`
	Status string `json:"status"`
}

// Protected by the owning Contact mutex and the existing history OS lock.
// Separate authenticated file: previous clients must not process this queue.
type Outbox struct {
	history *History
	wallet  string
	records []QueuedMessage
}

func (q *Outbox) path() string { return filepath.Join(q.history.dir, digest(q.wallet)+".aoq") }
func (q *Outbox) aad() []byte  { return []byte(outboxMagic + q.history.scope + "\x00" + q.wallet) }
func validQueuedText(text string) bool {
	return len(text) <= 2000 && utf8.ValidString(text) && strings.TrimSpace(text) != ""
}
func openOutbox(h *History, wallet string) (*Outbox, error) {
	q := &Outbox{history: h, wallet: wallet}
	raw, err := boundedRead(q.path(), historyMaxFile)
	if errors.Is(err, os.ErrNotExist) {
		return q, nil
	}
	if err != nil {
		return nil, err
	}
	n := h.aead.NonceSize()
	if len(raw) < len(outboxMagic)+n+h.aead.Overhead() || string(raw[:len(outboxMagic)]) != outboxMagic {
		return nil, errors.New("invalid encrypted outbox")
	}
	body := raw[len(outboxMagic):]
	plain, err := h.aead.Open(nil, body[:n], body[n:], q.aad())
	if err != nil {
		return nil, errors.New("outbox authentication failed; original retained")
	}
	if err = json.Unmarshal(plain, &q.records); err != nil {
		return nil, err
	}
	if len(q.records) > outboxLimit {
		return nil, errors.New("outbox limit exceeded")
	}
	seen := map[string]bool{}
	for _, m := range q.records {
		id, e := hex.DecodeString(m.ID)
		_, te := time.Parse(time.RFC3339Nano, m.Time)
		if e != nil || len(id) != 16 || seen[m.ID] || te != nil || !validQueuedText(m.Text) || (m.Status != outboxPending && m.Status != outboxUncertain && m.Status != outboxTransmitted && m.Status != outboxInFlight && m.Status != outboxDelivered) {
			return nil, errors.New("invalid outbox record")
		}
		seen[m.ID] = true
	}
	return q, nil
}
func (q *Outbox) commit(next []QueuedMessage) error {
	if len(next) > outboxLimit {
		return errors.New("outbox full")
	}
	plain, err := json.Marshal(next)
	if err != nil {
		return err
	}
	nonce := make([]byte, q.history.aead.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return err
	}
	raw := append([]byte(outboxMagic), nonce...)
	raw = q.history.aead.Seal(raw, nonce, plain, q.aad())
	if len(raw) > historyMaxFile {
		return errors.New("outbox file too large")
	}
	if err = atomicHistoryWrite(q.path(), raw, q.history.replace); err != nil {
		return err
	}
	q.records = next
	return nil
}
func (q *Outbox) enqueue(text string) error {
	if !validQueuedText(text) {
		return errors.New("Invalid message (max 2000 bytes)")
	}
	next := append([]QueuedMessage(nil), q.records...)
	if len(next) >= outboxLimit {
		found := -1
		for i, m := range next {
			if m.Status == outboxTransmitted || m.Status == outboxDelivered {
				found = i
				break
			}
		}
		if found < 0 {
			return errors.New("Outbox full; pending or unconfirmed messages retained")
		}
		next = append(next[:found], next[found+1:]...)
	}
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return err
	}
	next = append(next, QueuedMessage{hex.EncodeToString(id), text, time.Now().Format(time.RFC3339Nano), outboxPending})
	return q.commit(next)
}
func (q *Outbox) pendingIndex() int {
	for i, m := range q.records {
		if m.Status == outboxPending {
			return i
		}
	}
	return -1
}
func (q *Outbox) unresolved() bool {
	for _, m := range q.records {
		if m.Status != outboxTransmitted && m.Status != outboxDelivered {
			return true
		}
	}
	return false
}

// Legacy string protocol has no receipt or deduplication. Commit uncertainty
// before any network write. Never silently retry an ambiguous write or crash.
func (q *Outbox) transmitOne(write func(string) error) error {
	i := q.pendingIndex()
	if i < 0 {
		return nil
	}
	next := append([]QueuedMessage(nil), q.records...)
	next[i].Status = outboxUncertain
	if err := q.commit(next); err != nil {
		return err
	}
	if err := write(q.records[i].Text); err != nil {
		return err
	}
	next = append([]QueuedMessage(nil), q.records...)
	next[i].Status = outboxTransmitted
	return q.commit(next)
}

// Only explicit user action can discard an unresolved item; it may already have
// reached a legacy recipient if it was uncertain.
func (q *Outbox) discard(id string) error {
	for i, m := range q.records {
		if m.ID != id {
			continue
		}
		if m.Status != outboxPending && m.Status != outboxUncertain {
			return errors.New("Already transmitted; use history clear")
		}
		next := append([]QueuedMessage(nil), q.records...)
		return q.commit(append(next[:i], next[i+1:]...))
	}
	return errors.New("Unknown outbox item")
}
