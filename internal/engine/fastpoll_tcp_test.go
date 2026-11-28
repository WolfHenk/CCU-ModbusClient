// -----------------------------------------------------------------------------
// Projekt:      CCU-ModbusClient
// Datei:        internal/engine/fastpoll_tcp_test.go
// Ersteller:    Wolfram Henkel
// Datum:        28. Nov. 2026
// Version:      0.3.9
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

package engine

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/WolfHenk/CCU-ModbusClient/internal/config"
)

type wireReq struct {
	at   time.Time
	fc   byte
	addr uint16
}

// pollServer is a minimal Modbus/TCP server for FC01/02/05 with optional
// per-request delay; it records every request with its arrival time.
type pollServer struct {
	ln    net.Listener
	delay time.Duration
	mu    sync.Mutex
	reqs  []wireReq
	conns int
}

func newPollServer(t *testing.T, delay time.Duration) *pollServer {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &pollServer{ln: ln, delay: delay}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s.mu.Lock()
			s.conns++
			s.mu.Unlock()
			go s.serve(c)
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return s
}

func (s *pollServer) serve(c net.Conn) {
	defer c.Close()
	for {
		h := make([]byte, 7)
		if _, err := io.ReadFull(c, h); err != nil {
			return
		}
		b := make([]byte, int(binary.BigEndian.Uint16(h[4:]))-1)
		if _, err := io.ReadFull(c, b); err != nil {
			return
		}
		fc, addr := b[0], binary.BigEndian.Uint16(b[1:])
		s.mu.Lock()
		s.reqs = append(s.reqs, wireReq{time.Now(), fc, addr})
		s.mu.Unlock()
		if s.delay > 0 {
			time.Sleep(s.delay)
		}
		var pdu []byte
		switch fc {
		case 1, 2:
			pdu = []byte{fc, 1, 0}
		case 5:
			pdu = append([]byte(nil), b[:5]...)
		default:
			pdu = []byte{fc | 0x80, 1}
		}
		out := make([]byte, 7+len(pdu))
		copy(out, h[:4])
		binary.BigEndian.PutUint16(out[4:], uint16(len(pdu)+1))
		out[6] = h[6]
		copy(out[7:], pdu)
		if _, err := c.Write(out); err != nil {
			return
		}
	}
}

func (s *pollServer) snapshot() []wireReq {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]wireReq(nil), s.reqs...)
}

func pollDevice(addr string, regs ...config.Register) config.Device {
	host, port, _ := net.SplitHostPort(addr)
	p := 0
	for _, ch := range port {
		p = p*10 + int(ch-'0')
	}
	return config.Device{ID: "d", Name: "D", Enabled: true, Host: host, Port: p, UnitID: 1, CCUAddress: "MBC000000F001", TimeoutMS: 1000, Registers: regs}
}

func inReg(id string, addr uint16, ms int) config.Register {
	r := config.Register{ID: id, Name: id, Enabled: true, Type: "coil", CoilDirection: "input", DataType: "bool", Address: addr, PollMS: ms}
	config.NormalizePoll(&r)
	return r
}

func runEngine(t *testing.T, d config.Device, dur time.Duration, during func(e *Engine)) {
	t.Helper()
	cfg := &config.Config{Devices: []config.Device{d}}
	config.ApplyDefaults(cfg)
	e := New()
	ctx, cancel := context.WithCancel(context.Background())
	e.Start(ctx, cfg)
	if during != nil {
		during(e)
	}
	time.Sleep(dur)
	cancel()
	time.Sleep(50 * time.Millisecond)
}

func countAddr(reqs []wireReq, fc byte, addr uint16) []time.Time {
	var out []time.Time
	for _, r := range reqs {
		if r.fc == fc && r.addr == addr {
			out = append(out, r.at)
		}
	}
	return out
}

// Effective request rates on the wire match 100/250/500/1000 ms and 2 s;
// no register is polled twice within one interval.
func TestFastPollWireRates(t *testing.T) {
	s := newPollServer(t, 0)
	d := pollDevice(s.ln.Addr().String(), inReg("a", 1, 100), inReg("b", 2, 250), inReg("c", 3, 500), inReg("e", 4, 1000), inReg("f", 5, 2000))
	const dur = 4 * time.Second
	runEngine(t, d, dur, nil)
	reqs := s.snapshot()
	for _, tc := range []struct {
		addr uint16
		iv   time.Duration
	}{{1, 100 * time.Millisecond}, {2, 250 * time.Millisecond}, {3, 500 * time.Millisecond}, {4, time.Second}, {5, 2 * time.Second}} {
		ts := countAddr(reqs, 1, tc.addr)
		want := int(dur/tc.iv) + 1
		if len(ts) < want*85/100 || len(ts) > want+1 {
			t.Errorf("addr %d interval %v: %d requests, want about %d", tc.addr, tc.iv, len(ts), want)
		}
		for i := 1; i < len(ts); i++ {
			if gap := ts[i].Sub(ts[i-1]); gap < tc.iv*7/10 {
				t.Errorf("addr %d: double poll, gap %v < interval %v", tc.addr, gap, tc.iv)
			}
		}
		if len(ts) > 1 {
			mean := ts[len(ts)-1].Sub(ts[0]) / time.Duration(len(ts)-1)
			if mean < tc.iv*95/100 || mean > tc.iv*115/100 {
				t.Errorf("addr %d: mean interval %v, want %v", tc.addr, mean, tc.iv)
			}
			t.Logf("addr %d: %d requests, mean %v", tc.addr, len(ts), mean)
		}
	}
	s.mu.Lock()
	conns := s.conns
	s.mu.Unlock()
	if conns != 1 {
		t.Errorf("%d TCP connections, want 1", conns)
	}
}

// A slow device (300 ms per answer) with a 100 ms register: the poller falls
// back to the device's pace, builds no backlog, and writes are not starved.
func TestFastPollSlowDeviceNoBacklogWritesFirst(t *testing.T) {
	s := newPollServer(t, 300*time.Millisecond)
	out := config.Register{ID: "o", Name: "o", Enabled: true, Type: "coil", CoilDirection: "output", DataType: "bool", Address: 9, PollSeconds: 3600}
	d := pollDevice(s.ln.Addr().String(), inReg("a", 1, 100), inReg("b", 2, 100), out)
	sentCh := make(chan time.Time, 1)
	runEngine(t, d, 2500*time.Millisecond, func(e *Engine) {
		go func() {
			time.Sleep(time.Second)
			sentCh <- time.Now()
			if !e.EnqueueCoil("d", "o", true) {
				t.Error("write rejected")
			}
		}()
	})
	reqs := s.snapshot()
	polls := len(countAddr(reqs, 1, 1)) + len(countAddr(reqs, 1, 2))
	if max := int(2500*time.Millisecond/(300*time.Millisecond)) + 3; polls > max {
		t.Errorf("%d polls in 2.5 s at 300 ms per answer, max %d", polls, max)
	}
	w := countAddr(reqs, 5, 9)
	if len(w) != 1 {
		t.Fatalf("%d FC05 writes, want exactly 1", len(w))
	}
	sent := <-sentCh
	if lat := w[0].Sub(sent); lat > 400*time.Millisecond {
		t.Errorf("write waited %v behind polls", lat)
	}
	// both fast registers get served (round robin by due time, no starvation)
	if len(countAddr(reqs, 1, 1)) < 2 || len(countAddr(reqs, 1, 2)) < 2 {
		t.Errorf("starvation: a=%d b=%d", len(countAddr(reqs, 1, 1)), len(countAddr(reqs, 1, 2)))
	}
	// the output coil register with 3600 s is polled once at start only
	if n := len(countAddr(reqs, 1, 9)); n != 1 {
		t.Errorf("output coil polled %d times", n)
	}
}

// An unreachable device (connection accepted and dropped) is not hammered
// by a 100 ms register: at most one attempt per second.
func TestFastPollUnreachableBackoff(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var mu sync.Mutex
	accepts := 0
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			accepts++
			mu.Unlock()
			c.Close()
		}
	}()
	d := pollDevice(ln.Addr().String(), inReg("a", 1, 100))
	runEngine(t, d, 3*time.Second, nil)
	mu.Lock()
	defer mu.Unlock()
	if accepts > 5 {
		t.Errorf("%d connection attempts in 3 s with 100 ms register", accepts)
	}
	if accepts < 2 {
		t.Errorf("only %d attempts: device is not retried", accepts)
	}
}

func TestNextDueSkipsMissedSlots(t *testing.T) {
	base := time.Unix(1000, 0)
	iv := 100 * time.Millisecond
	if n, sk := nextDue(base, base.Add(10*time.Millisecond), iv); !n.Equal(base.Add(iv)) || sk != 0 {
		t.Fatalf("normal: %v %d", n.Sub(base), sk)
	}
	n, sk := nextDue(base, base.Add(350*time.Millisecond), iv)
	if !n.Equal(base.Add(400*time.Millisecond)) || sk != 3 {
		t.Fatalf("late: %v skipped %d", n.Sub(base), sk)
	}
	if n, _ := nextDue(base, base.Add(400*time.Millisecond), iv); !n.Equal(base.Add(500 * time.Millisecond)) {
		t.Fatalf("exact boundary: %v", n.Sub(base))
	}
}
