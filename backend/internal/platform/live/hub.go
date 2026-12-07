// Package live tells connected phones that something happened, so they can
// sync at once instead of at their next scheduled one. A message is only a
// nudge: it carries no figures, and nothing depends on it arriving, because a
// phone also syncs on its own and again whenever it reconnects.
//
// The hub is in this process's memory. With more than one API instance, a phone
// only hears about what its own instance handled; that would need PostgreSQL
// LISTEN/NOTIFY (or similar) between them.
package live

import (
	"sync"

	"github.com/google/uuid"
)

// Event is one message to the phones. It must not carry anything that not every
// recipient may see: in particular no weight, as a washing station weighs blind.
type Event struct {
	Type             string     `json:"type"`
	DispatchID       *uuid.UUID `json:"dispatch_id,omitempty"`
	FromFacilityID   *uuid.UUID `json:"from_facility_id,omitempty"`
	ToFacilityID     *uuid.UUID `json:"to_facility_id,omitempty"`
	ToFacilityName   string     `json:"to_facility_name,omitempty"`
	FromFacilityName string     `json:"from_facility_name,omitempty"`
	TransporterName  string     `json:"transporter_name,omitempty"`
	SlipNumber       string     `json:"slip_number,omitempty"`
}

// Subscriber is one connection. Wants decides which events it gets, by their
// type and the facility they are news for.
type Subscriber struct {
	org    uuid.UUID
	user   uuid.UUID
	wants  func(eventType string, facility uuid.UUID) bool
	Events chan Event
}

type Hub struct {
	mu     sync.Mutex
	subs   map[*Subscriber]struct{}
	closed bool
	done   chan struct{}
}

func NewHub() *Hub { return &Hub{subs: map[*Subscriber]struct{}{}, done: make(chan struct{})} }

// Done is closed when the server is shutting down.
func (h *Hub) Done() <-chan struct{} { return h.done }

func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.closed {
		h.closed = true
		close(h.done)
	}
}

func (h *Hub) Subscribe(org, user uuid.UUID, wants func(string, uuid.UUID) bool) *Subscriber {
	s := &Subscriber{org: org, user: user, wants: wants, Events: make(chan Event, 16)}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.subs[s] = struct{}{}
	return s
}

func (h *Hub) Unsubscribe(s *Subscriber) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.subs, s)
}

// Count is how many connections are listening.
func (h *Hub) Count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// Publish sends an event to the organization's subscribers who want it, except
// actor, who did the thing and needs no telling. It never blocks: a connection
// too far behind misses it and catches up by syncing.
func (h *Hub) Publish(org, facility, actor uuid.UUID, e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		if s.org != org || s.user == actor || !s.wants(e.Type, facility) {
			continue
		}
		select {
		case s.Events <- e:
		default:
		}
	}
}
