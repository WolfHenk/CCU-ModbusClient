// -----------------------------------------------------------------------------
// Projekt:      CCU-ModbusClient
// Datei:        internal/ccurpc/subscribers.go
// Ersteller:    Wolfram Henkel
// Datum:        26. Nov. 2026
// Version:      0.3.8
//
// Copyright (c) 2026 Wolfram Henkel.
//
// Lizenz:       CCU-ModbusClient-Lizenz für kostenfreie Nutzung und
//               Weitergabe, Version 1.1.
//
// Private und gewerbliche Nutzung sind erlaubt.
// Die Software und Änderungen dürfen nur kostenlos unter
// derselben Lizenz und mit vollständigem Quellcode weitergegeben werden.
//
// Vollständiger Lizenztext: LICENSE
// -----------------------------------------------------------------------------

package ccurpc

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// EventSink accepts change notifications without performing network I/O.
type EventSink interface {
	Enqueue(PointEvent) error
}

// Subscribers delivers events to additional XML-RPC clients (for example
// CCU-Historian) that register with init(url, name) like at any CCU
// interface. The ReGa path stays separate and unchanged: Fanout first hands
// every event to the ReGa queue; only if ReGa accepted it, it is copied to the
// subscribers. A slow or dead subscriber never blocks or delays ReGa: its own
// queue is bounded and it is dropped after DropAfter of failed delivery
// (clients re-register by themselves, CCU-Historian after its reinit timeout).
type Subscribers struct {
	ctx       context.Context
	catalog   *MemoryCatalog
	primary   *EventQueue
	mu        sync.Mutex
	subs      map[string]*subscriber
	Max       int
	QueueSize int
	Retry     time.Duration
	DropAfter time.Duration
	Delay     time.Duration // before newDevices, so init() returns first
	NewClient func(url string) Client
}

type subscriber struct {
	url, id string
	queue   *EventQueue
	cancel  context.CancelFunc
	dropped int
}

func NewSubscribers(ctx context.Context, catalog *MemoryCatalog, primary *EventQueue) *Subscribers {
	return &Subscribers{ctx: ctx, catalog: catalog, primary: primary, subs: make(map[string]*subscriber),
		Max: 4, QueueSize: 1024, Retry: 2 * time.Second, DropAfter: 2 * time.Minute, Delay: 200 * time.Millisecond,
		NewClient: func(u string) Client { return Client{URL: u} }}
}

// Enqueue implements EventSink for the event pump.
func (s *Subscribers) Enqueue(ev PointEvent) error {
	if err := s.primary.Enqueue(ev); err != nil {
		return err // stays in the catalog; subscribers get it with the retry
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sub := range s.subs {
		if sub.queue.Enqueue(ev) != nil {
			sub.dropped++
		}
	}
	return nil
}

// ValidateSubscriber checks an init() from a client other than ReGa.
func ValidateSubscriber(receiver, id string) error {
	u, err := url.Parse(receiver)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return fmt.Errorf("receiver %q: only http(s)://host:port/path allowed", receiver)
	}
	if len(id) == 0 || len(id) > 64 {
		return errors.New("interface name must have 1..64 characters")
	}
	for _, r := range id {
		if r <= ' ' || r > '~' {
			return fmt.Errorf("interface name %q contains invalid characters", id)
		}
	}
	return nil
}

// Subscribe registers or replaces the subscriber for receiver. It performs no
// network I/O itself; announcement and delivery run asynchronously.
func (s *Subscribers) Subscribe(receiver, id string) error {
	receiver, id = strings.TrimSpace(receiver), strings.TrimSpace(id)
	if err := ValidateSubscriber(receiver, id); err != nil {
		return err
	}
	q, err := NewEventQueue(s.QueueSize)
	if err != nil {
		return err
	}
	var result error
	// Lock order catalog -> subscribers, as in MoveEvents -> Enqueue. Holding
	// the catalog lock makes the initial state and the later events a gapless,
	// correctly ordered sequence.
	s.catalog.withPublishedValues(func(initial []PointEvent) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if old, ok := s.subs[receiver]; ok {
			old.cancel()
			delete(s.subs, receiver)
		}
		if len(s.subs) >= s.Max {
			result = fmt.Errorf("too many subscribers (max %d)", s.Max)
			return
		}
		ctx, cancel := context.WithCancel(s.ctx)
		sub := &subscriber{url: receiver, id: id, queue: q, cancel: cancel}
		for _, ev := range initial {
			_ = q.Enqueue(ev)
		}
		s.subs[receiver] = sub
		go s.run(ctx, sub)
	})
	return result
}

// withPublishedValues calls fn with the current value of every point already
// published to the CCU, while holding the catalog lock.
func (c *MemoryCatalog) withPublishedValues(fn func([]PointEvent)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []PointEvent
	addrs := make([]string, 0, len(c.channels))
	for a := range c.channels {
		addrs = append(addrs, a)
	}
	sort.Strings(addrs)
	for _, a := range addrs {
		for _, p := range c.channels[a].Points {
			if c.published[a+"."+p.ID] {
				out = append(out, PointEvent{Address: a, Key: p.ID, Value: p.Value})
			}
		}
	}
	fn(out)
}

// Unsubscribe implements init(url) without interface name.
func (s *Subscribers) Unsubscribe(receiver string) {
	receiver = strings.TrimSpace(receiver)
	s.mu.Lock()
	defer s.mu.Unlock()
	if sub, ok := s.subs[receiver]; ok {
		sub.cancel()
		delete(s.subs, receiver)
	}
}

// Count returns the number of active subscribers.
func (s *Subscribers) Count() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.subs) }

func (s *Subscribers) remove(sub *subscriber) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, ok := s.subs[sub.url]; ok && cur == sub {
		sub.cancel()
		delete(s.subs, sub.url)
	}
}

func (s *Subscribers) run(ctx context.Context, sub *subscriber) {
	client := s.NewClient(sub.url)
	failingSince := time.Time{}
	fail := func() bool { // true: give up
		if failingSince.IsZero() {
			failingSince = time.Now()
		}
		return time.Since(failingSince) >= s.DropAfter
	}
	wait := func(d time.Duration) bool {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			return true
		}
	}
	if !wait(s.Delay) {
		return
	}
	for {
		entries, err := s.catalog.ListDevices()
		if err == nil && len(entries) > 0 {
			_, err = client.Call(ctx, "newDevices", String(sub.id), Array(entries...))
		}
		if err == nil {
			break
		}
		if ctx.Err() != nil || fail() {
			s.remove(sub)
			return
		}
		if !wait(s.Retry) {
			return
		}
	}
	failingSince = time.Time{}
	sender := XMLRPCEventSender{Client: client, InterfaceID: sub.id}
	send := func(c context.Context, ev PointEvent) error {
		err := sender.Send(c, ev)
		if err == nil {
			failingSince = time.Time{}
			return nil
		}
		if fail() {
			s.remove(sub) // cancels ctx, Run returns
		}
		return err
	}
	_ = sub.queue.Run(ctx, send, s.Retry)
}
