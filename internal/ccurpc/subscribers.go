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
	"log"
	"net"
	"net/http"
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
// interface, and fans every event out to ReGa and to them independently:
//   - ReGa's path (numeric interface ID, its own queue and delivery) is
//     unchanged. If ReGa's queue is full, the event waits in an ordered ReGa
//     backlog here (formerly in the catalog) and is pushed first on the
//     next pump tick; subscribers get it immediately. The backlog is
//     bounded (BacklogMax); on overflow ReGa gets the current state again.
//   - Each subscriber has its own bounded queue. On overflow the subscriber
//     is marked, the loss is logged, and as soon as its queue has drained it
//     gets the current state again (resync).
//   - A subscriber that cannot be reached for DropAfter is removed; clients
//     re-register by themselves (CCU-Historian after its reinit timeout).
type Subscribers struct {
	ctx       context.Context
	catalog   *MemoryCatalog
	primary   *EventQueue
	mu        sync.Mutex
	subs      map[string]*subscriber
	backlog   []PointEvent // ReGa events not yet accepted by its queue
	// BacklogMax bounds the ReGa backlog. Beyond it ReGa's share is dropped,
	// logged, and the current state is resent to ReGa once the backlog has
	// drained (regaOverflow).
	BacklogMax   int
	regaOverflow bool
	regaDropped  int
	Max       int
	QueueSize int
	Retry     time.Duration
	DropAfter time.Duration
	Delay     time.Duration // before newDevices, so init() returns first
	NewClient func(url string) Client
	Logf      func(format string, args ...any)
}

type subscriber struct {
	url, id  string
	queue    *EventQueue
	cancel   context.CancelFunc
	overflow bool // events were dropped; resync when the queue is empty
	dropped  int  // dropped since the last resync
}

func NewSubscribers(ctx context.Context, catalog *MemoryCatalog, primary *EventQueue) *Subscribers {
	return &Subscribers{ctx: ctx, catalog: catalog, primary: primary, subs: make(map[string]*subscriber),
		Max: 4, QueueSize: 1024, BacklogMax: 4096, Retry: 2 * time.Second, DropAfter: 2 * time.Minute, Delay: 200 * time.Millisecond,
		NewClient: subscriberClient, Logf: log.Printf}
}

// subscriberClient never follows redirects: the validated URL is the only
// target.
func subscriberClient(u string) Client {
	return Client{URL: u, HTTP: &http.Client{Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Enqueue implements EventSink for the event pump. It never fails: ReGa's
// share waits in the backlog, a subscriber's share is dropped and resynced.
func (s *Subscribers) Enqueue(ev PointEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flushLocked()
	if len(s.backlog) > 0 || s.primary.Enqueue(ev) != nil {
		if len(s.backlog) < s.BacklogMax {
			s.backlog = append(s.backlog, ev)
		} else {
			if !s.regaOverflow {
				s.logf("ReGa backlog full (%d events): values are dropped until the current state is resent", s.BacklogMax)
			}
			s.regaOverflow = true
			s.regaDropped++
		}
	}
	for _, sub := range s.subs {
		s.offerLocked(sub, ev)
	}
	return nil
}

// Flush pushes the ReGa backlog in order; the pump calls it every tick,
// outside the catalog lock. After a ReGa overflow it resends the current
// state to ReGa once the backlog has drained.
func (s *Subscribers) Flush() {
	s.mu.Lock()
	s.flushLocked()
	resync := s.regaOverflow && len(s.backlog) == 0
	s.mu.Unlock()
	if !resync {
		return
	}
	s.catalog.withPublishedValues(func(current []PointEvent) { // lock order catalog -> subscribers
		s.mu.Lock()
		defer s.mu.Unlock()
		if !s.regaOverflow || len(s.backlog) > 0 {
			return
		}
		s.logf("ReGa: %d values were dropped, resending current state (%d values)", s.regaDropped, len(current))
		s.regaOverflow, s.regaDropped = false, 0
		s.backlog = append(s.backlog, current...)
		s.flushLocked()
	})
}

// Backlog returns the number of events still waiting for ReGa's queue.
func (s *Subscribers) Backlog() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.backlog) }

func (s *Subscribers) flushLocked() {
	n := 0
	for n < len(s.backlog) && s.primary.Enqueue(s.backlog[n]) == nil {
		n++
	}
	if n > 0 {
		s.backlog = append([]PointEvent(nil), s.backlog[n:]...)
	}
}

func (s *Subscribers) offerLocked(sub *subscriber, ev PointEvent) {
	if sub.queue.Enqueue(ev) == nil {
		return
	}
	if !sub.overflow {
		s.logf("subscriber %s (%s): queue full, values are dropped until the current state is resent", sub.url, sub.id)
	}
	sub.overflow = true
	sub.dropped++
}

func (s *Subscribers) logf(format string, args ...any) {
	if s.Logf != nil {
		s.Logf(format, args...)
	}
}

// ValidateSubscriber checks an init() from a client other than ReGa. The
// callback must be http(s) to a literal loopback or private IP address
// (RFC 1918, IPv6 ULA): no host names, no public, link-local or multicast
// targets, no user info.
func ValidateSubscriber(receiver, id string) error {
	u, err := url.Parse(receiver)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return fmt.Errorf("receiver %q: only http(s)://ip:port/path allowed", receiver)
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil {
		return fmt.Errorf("receiver %q: host must be a literal IP address", receiver)
	}
	if !(ip.IsLoopback() || ip.IsPrivate()) {
		return fmt.Errorf("receiver %q: only loopback or private addresses allowed", receiver)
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
	var result error
	// Lock order catalog -> subscribers, as in MoveEvents -> Enqueue. Holding
	// the catalog lock makes the initial state and the later events a gapless,
	// correctly ordered sequence.
	s.catalog.withPublishedValues(func(initial []PointEvent) {
		size := s.QueueSize
		if size < 2*len(initial) {
			size = 2 * len(initial)
		}
		q, err := NewEventQueue(size)
		if err != nil {
			result = err
			return
		}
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
			s.offerLocked(sub, ev)
		}
		s.subs[receiver] = sub
		go s.run(ctx, sub)
	})
	return result
}

// resync resends the current state after an overflow, once the subscriber's
// queue is empty. Same lock order and ordering guarantee as Subscribe.
func (s *Subscribers) resync(sub *subscriber) {
	s.catalog.withPublishedValues(func(current []PointEvent) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if !sub.overflow || sub.queue.Len() > 0 {
			return
		}
		s.logf("subscriber %s (%s): %d values were dropped, resending current state (%d values)", sub.url, sub.id, sub.dropped, len(current))
		sub.overflow, sub.dropped = false, 0
		for _, ev := range current {
			s.offerLocked(sub, ev)
		}
	})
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

func (s *Subscribers) overflowed(sub *subscriber) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return sub.overflow
}

func (s *Subscribers) remove(sub *subscriber) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, ok := s.subs[sub.url]; ok && cur == sub {
		sub.cancel()
		delete(s.subs, sub.url)
		s.logf("subscriber %s (%s) removed: not reachable", sub.url, sub.id)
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
	idle := func() {
		if s.overflowed(sub) {
			s.resync(sub)
		}
	}
	_ = sub.queue.RunWithIdle(ctx, send, s.Retry, idle)
}
