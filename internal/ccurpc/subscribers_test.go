// -----------------------------------------------------------------------------
// Projekt:      CCU-ModbusClient
// Datei:        internal/ccurpc/subscribers_test.go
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
	"net/http/httptest"
	"testing"
	"time"

	"github.com/WolfHenk/CCU-ModbusClient/internal/config"
	"github.com/WolfHenk/CCU-ModbusClient/internal/model"
)

func subTestCatalog(t *testing.T) (*config.Config, *MemoryCatalog) {
	t.Helper()
	cfg := &config.Config{Devices: []config.Device{{ID: "d", Enabled: true, CCUAddress: "MBC03C801F601", NextChannel: 2,
		Registers: []config.Register{{ID: "t", Name: "T", Enabled: true, Type: "input", DataType: "float32", Factor: 1, Measurement: "temperature", Channel: 1, PollSeconds: 10}}}}}
	c, err := CatalogFromConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return cfg, c
}

func subTestValue(t *testing.T, cfg *config.Config, c *MemoryCatalog, v float64) {
	t.Helper()
	st := model.DeviceState{ID: "d", Registers: []model.RegisterState{{ID: "t", Value: model.Value{Quality: model.QualityGood, Raw: float32(v), Value: v}}}}
	if err := c.ApplySnapshot(cfg, []model.DeviceState{st}); err != nil {
		t.Fatal(err)
	}
}

type subCall struct {
	method string
	args   []Value
}

func subReceiver(t *testing.T) (*httptest.Server, chan subCall) {
	t.Helper()
	calls := make(chan subCall, 64)
	h := NewHandler()
	for _, m := range []string{"newDevices", "event"} {
		m := m
		if err := h.Register(m, func(args []Value) (Value, error) { calls <- subCall{m, args}; return String(""), nil }); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv, calls
}

// nextCall skips events of the maintenance channel :0.
func nextCall(t *testing.T, calls chan subCall) subCall {
	t.Helper()
	for {
		select {
		case c := <-calls:
			if c.method == "event" && c.args[1].Text == "MBC03C801F601:0" {
				continue
			}
			return c
		case <-time.After(2 * time.Second):
			t.Fatal("no call received")
		}
	}
}

func countTemperatureEvents(t *testing.T, primary *EventQueue) int {
	t.Helper()
	primary.mu.Lock()
	defer primary.mu.Unlock()
	n := 0
	for _, ev := range primary.items {
		if ev.Key == "TEMPERATURE" {
			n++
		}
	}
	return n
}

// A subscriber gets newDevices with its own name, the current state, then
// every later change; ReGa's queue keeps receiving all events unchanged.
func TestSubscriberNewDevicesInitialStateAndEvents(t *testing.T) {
	cfg, cat := subTestCatalog(t)
	subTestValue(t, cfg, cat, 21.5)
	primary, _ := NewEventQueue(16)
	if _, err := cat.MoveEvents(primary); err != nil { // published before subscriber exists
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	subs := NewSubscribers(ctx, cat, primary)
	subs.Delay = 0
	srv, calls := subReceiver(t)
	if err := subs.Subscribe(srv.URL+"/RPC2", "TEST_HIST"); err != nil {
		t.Fatal(err)
	}
	c := nextCall(t, calls)
	if c.method != "newDevices" || c.args[0].Text != "TEST_HIST" || c.args[1].Kind != "array" || len(c.args[1].Array) == 0 {
		t.Fatalf("erwartet newDevices(TEST_HIST, [...]), bekommen %s %+v", c.method, c.args)
	}
	c = nextCall(t, calls)
	if c.method != "event" || c.args[0].Text != "TEST_HIST" || c.args[1].Text != "MBC03C801F601:1" || c.args[2].Text != "TEMPERATURE" || c.args[3].Text != "21.5" {
		t.Fatalf("Anfangszustand falsch: %s %+v", c.method, c.args)
	}
	subTestValue(t, cfg, cat, 22)
	if _, err := cat.MoveEvents(subs); err != nil {
		t.Fatal(err)
	}
	c = nextCall(t, calls)
	if c.method != "event" || c.args[3].Text != "22" {
		t.Fatalf("Aenderung falsch: %s %+v", c.method, c.args)
	}
	if n := countTemperatureEvents(t, primary); n != 2 {
		t.Fatalf("ReGa-Warteschlange hat %d statt 2 Ereignisse", n)
	}
}

// A dead subscriber is dropped and never holds back ReGa's events.
func TestDeadSubscriberDoesNotBlockReGa(t *testing.T) {
	cfg, cat := subTestCatalog(t)
	primary, _ := NewEventQueue(64)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	subs := NewSubscribers(ctx, cat, primary)
	subs.Delay, subs.Retry, subs.DropAfter, subs.QueueSize = 0, 10*time.Millisecond, 100*time.Millisecond, 2
	dead := httptest.NewServer(NewHandler())
	deadURL := dead.URL + "/RPC2"
	dead.Close()
	if err := subs.Subscribe(deadURL, "DEAD"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		subTestValue(t, cfg, cat, float64(i))
		if _, err := cat.MoveEvents(subs); err != nil {
			t.Fatalf("ReGa-Pfad blockiert bei Ereignis %d: %v", i, err)
		}
	}
	if n := countTemperatureEvents(t, primary); n != 10 {
		t.Fatalf("ReGa bekam %d statt 10 Ereignisse", n)
	}
	deadline := time.Now().Add(2 * time.Second)
	for subs.Count() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("toter Abonnent nicht entfernt")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// If ReGa's queue is full the event stays in the catalog; subscribers get it
// together with ReGa on the next move, never ahead of it.
func TestReGaQueueFullKeepsEventForBoth(t *testing.T) {
	cfg, cat := subTestCatalog(t)
	primary, _ := NewEventQueue(1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	subs := NewSubscribers(ctx, cat, primary)
	subs.Delay = time.Hour // no delivery in this test
	if err := subs.Subscribe("http://127.0.0.1:9/RPC2", "H"); err != nil {
		t.Fatal(err)
	}
	subTestValue(t, cfg, cat, 1)
	subTestValue(t, cfg, cat, 2)
	moved, err := cat.MoveEvents(subs)
	if moved != 1 || err == nil {
		t.Fatalf("moved %d err %v, erwartet 1 und Warteschlange voll", moved, err)
	}
	if q := subs.subs["http://127.0.0.1:9/RPC2"].queue.Len(); q != 1 {
		t.Fatalf("Abonnent hat %d statt 1 Ereignis", q)
	}
}

func TestSubscriberValidationAndLimit(t *testing.T) {
	_, cat := subTestCatalog(t)
	primary, _ := NewEventQueue(4)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	subs := NewSubscribers(ctx, cat, primary)
	subs.Delay = time.Hour
	for _, bad := range [][2]string{
		{"xmlrpc_bin://127.0.0.1:2001", "H"}, {"file:///etc/passwd", "H"}, {"http://", "H"},
		{"http://user:pw@host:1/", "H"}, {"http://host:1/", ""}, {"http://host:1/", "a b"},
	} {
		if err := subs.Subscribe(bad[0], bad[1]); err == nil {
			t.Fatalf("%q/%q haette abgelehnt werden muessen", bad[0], bad[1])
		}
	}
	for i := 0; i < subs.Max; i++ {
		if err := subs.Subscribe("http://127.0.0.1:"+string(rune('1'+i))+"/", "H"); err != nil {
			t.Fatal(err)
		}
	}
	if err := subs.Subscribe("http://127.0.0.1:9/", "H"); err == nil {
		t.Fatal("Obergrenze nicht durchgesetzt")
	}
	if err := subs.Subscribe("http://127.0.0.1:1/", "H2"); err != nil { // same URL replaces
		t.Fatalf("Ersetzen derselben URL: %v", err)
	}
	if subs.Count() != subs.Max {
		t.Fatalf("Anzahl %d", subs.Count())
	}
}

// init(url, name) from a non-ReGa client reaches OnInit; init(url) reaches
// OnDeinit and removes only that receiver.
func TestInitDeinitRoutesToSubscribers(t *testing.T) {
	_, cat := subTestCatalog(t)
	primary, _ := NewEventQueue(4)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	subs := NewSubscribers(ctx, cat, primary)
	subs.Delay = time.Hour
	reg := NewInterfaceRegistration()
	reg.OnInit = func(r, id string) error { return subs.Subscribe(r, id) }
	reg.OnDeinit = subs.Unsubscribe
	h := NewHandler()
	if err := reg.Register(h); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	cl := Client{URL: srv.URL}
	if _, err := cl.Call(ctx, "init", String("http://192.168.7.89:22198/RPC2"), String("TEST_CCU_MODBUS")); err != nil {
		t.Fatal(err)
	}
	if _, err := cl.Call(ctx, "init", String("http://192.168.7.90:22198/RPC2"), String("OTHER")); err != nil {
		t.Fatal(err)
	}
	if subs.Count() != 2 {
		t.Fatalf("%d Abonnenten", subs.Count())
	}
	if _, err := cl.Call(ctx, "init", String("http://192.168.7.89:22198/RPC2")); err != nil {
		t.Fatal(err)
	}
	if subs.Count() != 1 {
		t.Fatalf("nach Abmelden %d Abonnenten", subs.Count())
	}
}
