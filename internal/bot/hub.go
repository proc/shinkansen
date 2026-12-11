package bot

import (
	"sync"
	"time"
)

// Event is pushed to web subscribers. Kind is "log", "state" or "game".
type Event struct {
	Bot     string    `json:"bot"`
	Kind    string    `json:"kind"`
	Time    time.Time `json:"time"`
	Level   string    `json:"level,omitempty"`
	Message string    `json:"message,omitempty"`
	GameID  string    `json:"game_id,omitempty"`
	Data    any       `json:"data,omitempty"`
}

// Hub fans events out to subscribers; slow subscribers drop events rather
// than stall the bot.
type Hub struct {
	mu   sync.Mutex
	subs map[chan Event]struct{}
}

func NewHub() *Hub { return &Hub{subs: map[chan Event]struct{}{}} }

func (h *Hub) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 256)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		if _, ok := h.subs[ch]; ok {
			delete(h.subs, ch)
			close(ch)
		}
		h.mu.Unlock()
	}
}

func (h *Hub) Publish(e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- e:
		default:
		}
	}
}

// ring is a fixed-size log buffer.
type ring struct {
	mu    sync.Mutex
	items []Event
	next  int
	full  bool
}

func newRing(n int) *ring { return &ring{items: make([]Event, n)} }

func (r *ring) add(e Event) {
	r.mu.Lock()
	r.items[r.next] = e
	r.next = (r.next + 1) % len(r.items)
	if r.next == 0 {
		r.full = true
	}
	r.mu.Unlock()
}

func (r *ring) list() []Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []Event{} // never nil: the web UI expects a JSON array
	if r.full {
		out = append(out, r.items[r.next:]...)
	}
	return append(out, r.items[:r.next]...)
}
