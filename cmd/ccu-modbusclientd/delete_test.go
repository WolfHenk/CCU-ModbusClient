// -----------------------------------------------------------------------------
// Projekt:      CCU-ModbusClient
// Datei:        cmd/ccu-modbusclientd/delete_test.go
// Ersteller:    Wolfram Henkel
// Datum:        02. Dez. 2026
// Version:      0.3.11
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

package main

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WolfHenk/CCU-ModbusClient/internal/ccurpc"
	"github.com/WolfHenk/CCU-ModbusClient/internal/config"
)

const deleteTestConfig = `{"schema":2,"devices":[` +
	`{"id":"a","name":"A","enabled":true,"host":"192.168.3.207","port":502,"unit_id":1,"ccu_address":"MBC03CF01F601","timeout_ms":1500,"registers":[]},` +
	`{"id":"b","name":"B","enabled":true,"host":"192.168.3.208","port":502,"unit_id":1,"ccu_address":"MBC03D001F601","timeout_ms":1500,"registers":[]}]}`

func deleteTestService(t *testing.T) (*deleteService, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(deleteTestConfig), 0600); err != nil {
		t.Fatal(err)
	}
	s := newDeleteService(path, "", map[string]bool{})
	s.backoff = []time.Duration{10 * time.Millisecond}
	return s, path
}

func callDelete(t *testing.T, s *deleteService, args ...ccurpc.Value) (ccurpc.Value, error) {
	t.Helper()
	h := ccurpc.NewHandler()
	if err := s.register(h); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	return ccurpc.Client{URL: srv.URL}.Call(context.Background(), "deleteDevice", args...)
}

func TestDeleteDeviceRemovesOnlyThatDevice(t *testing.T) {
	s, path := deleteTestService(t)
	if _, err := callDelete(t, s, ccurpc.String("MBC03D001F601"), ccurpc.Integer(0)); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(path)
	if err != nil || len(c.Devices) != 1 || c.Devices[0].ID != "a" || c.Devices[0].CCUAddress != "MBC03CF01F601" {
		t.Fatalf("config %+v err %v", c, err)
	}
	if p, _ := config.LoadPending(path); len(p) != 1 || p[0] != "MBC03D001F601" {
		t.Fatalf("pending %v", p)
	}
	// Idempotent: a second call changes nothing and does not fail.
	if _, err := callDelete(t, s, ccurpc.String("MBC03D001F601"), ccurpc.Integer(2)); err != nil {
		t.Fatal(err)
	}
	if c2, _ := config.Load(path); len(c2.Devices) != 1 {
		t.Fatal("second delete changed the configuration")
	}
	if p, _ := config.LoadPending(path); len(p) != 1 {
		t.Fatalf("pending duplicated: %v", p)
	}
}

func TestDeleteDeviceRejectsChannelsAndForeignAddresses(t *testing.T) {
	s, path := deleteTestService(t)
	before, _ := os.ReadFile(path)
	for _, args := range [][]ccurpc.Value{
		{ccurpc.String("MBC03D001F601:1"), ccurpc.Integer(0)},
		{ccurpc.String("NEQ1234567"), ccurpc.Integer(0)},
		{ccurpc.String(""), ccurpc.Integer(0)},
		{ccurpc.String("MBC03D001F601"), ccurpc.String("x")},
		{ccurpc.Integer(1)},
	} {
		if _, err := callDelete(t, s, args...); err == nil {
			t.Fatalf("accepted %+v", args)
		}
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("configuration changed")
	}
	if p, _ := config.LoadPending(path); len(p) != 0 {
		t.Fatalf("pending %v", p)
	}
}

func TestDeleteDeviceOrphanOnlyPending(t *testing.T) {
	s, path := deleteTestService(t)
	before, _ := os.ReadFile(path)
	if _, err := callDelete(t, s, ccurpc.String("MBC766A01F601"), ccurpc.Integer(0)); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("configuration rewritten for an unconfigured address")
	}
	if p, _ := config.LoadPending(path); len(p) != 1 || p[0] != "MBC766A01F601" {
		t.Fatalf("pending %v", p)
	}
}

type fakeReGa struct {
	mu        sync.Mutex
	calls     []string
	failFirst int // number of calls that fail
	onCall    func(addr string)
}

func (f *fakeReGa) server(t *testing.T) *httptest.Server {
	h := ccurpc.NewHandler()
	if err := h.Register("deleteDevices", func(args []ccurpc.Value) (ccurpc.Value, error) {
		if len(args) != 2 || args[0].Text != "1148" || len(args[1].Array) != 1 {
			return ccurpc.Value{}, errors.New("bad args")
		}
		addr := args[1].Array[0].Text
		f.mu.Lock()
		f.calls = append(f.calls, addr)
		fail := f.failFirst > 0
		if fail {
			f.failFirst--
		}
		hook := f.onCall
		f.mu.Unlock()
		if hook != nil {
			hook(addr)
		}
		if fail {
			return ccurpc.Value{}, errors.New("rega down")
		}
		return ccurpc.String(""), nil
	}); err != nil {
		t.Fatal(err)
	}
	return httptest.NewServer(h)
}

func (f *fakeReGa) called() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func addPending(t *testing.T, path string, a ...string) {
	t.Helper()
	unlock, err := config.LockConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err := config.AddPending(path, a...); err != nil {
		t.Fatal(err)
	}
}

func waitPendingEmpty(t *testing.T, path string) {
	t.Helper()
	for i := 0; i < 300; i++ {
		if p, _ := config.LoadPending(path); len(p) == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	p, _ := config.LoadPending(path)
	t.Fatalf("pending not empty: %v", p)
}

// Configured addresses (running catalog or saved file) are never deleted.
func TestPendingNeverDeletesConfiguredDevice(t *testing.T) {
	s, path := deleteTestService(t)
	s.announced = map[string]bool{"MBC03CF01F601": true}
	// MBC03D001F601 is in the saved file (re-added after deletion).
	addPending(t, path, "MBC03CF01F601", "MBC03D001F601", "MBC766A01F601")
	rega := &fakeReGa{}
	srv := rega.server(t)
	defer srv.Close()
	s.rega = ccurpc.Client{URL: srv.URL}
	if left := s.processPending(context.Background(), "1148"); left != 0 {
		t.Fatalf("left %d", left)
	}
	if c := rega.called(); len(c) != 1 || c[0] != "MBC766A01F601" {
		t.Fatalf("ReGa calls %v", c)
	}
	if p, _ := config.LoadPending(path); len(p) != 0 {
		t.Fatalf("pending %v", p)
	}
	if _, err := os.Stat(config.PendingPath(path)); !os.IsNotExist(err) {
		t.Fatal("empty pending file not removed")
	}
}

// A transient ReGa failure is retried while running, without restart.
func TestPendingRetriesTransientFailure(t *testing.T) {
	s, path := deleteTestService(t)
	addPending(t, path, "MBC766A01F601")
	rega := &fakeReGa{failFirst: 2}
	srv := rega.server(t)
	defer srv.Close()
	s.rega = ccurpc.Client{URL: srv.URL}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.startPendingWorker(ctx, "1148")
	waitPendingEmpty(t, path)
	if c := rega.called(); len(c) != 3 {
		t.Fatalf("expected 2 failures and 1 success, calls %v", c)
	}
}

// Re-adding the address while its deletion waits for a retry: the device
// stays, the pending entry is dropped.
func TestPendingReAddDuringRetry(t *testing.T) {
	s, path := deleteTestService(t)
	// remove B from the file, as a save would
	if _, err := s.deleteFromConfig("MBC03D001F601"); err != nil {
		t.Fatal(err)
	}
	rega := &fakeReGa{failFirst: 1}
	srv := rega.server(t)
	defer srv.Close()
	s.rega = ccurpc.Client{URL: srv.URL}
	s.backoff = []time.Duration{200 * time.Millisecond}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.startPendingWorker(ctx, "1148")
	time.Sleep(50 * time.Millisecond) // first (failing) attempt done
	if err := os.WriteFile(path, []byte(deleteTestConfig), 0600); err != nil {
		t.Fatal(err)
	}
	waitPendingEmpty(t, path)
	if c := rega.called(); len(c) != 1 {
		t.Fatalf("re-added device was deleted in the CCU: calls %v", c)
	}
}

// Several deletions in a row lead to exactly one restart.
func TestSingleRestartForSeveralDeletes(t *testing.T) {
	s, path := deleteTestService(t)
	var restarts int32
	s.restartFn = func() error { atomic.AddInt32(&restarts, 1); return nil }
	s.restartDelay = 50 * time.Millisecond
	for _, a := range []string{"MBC03D001F601", "MBC03CF01F601", "MBC766A01F601"} {
		if _, err := callDelete(t, s, ccurpc.String(a), ccurpc.Integer(0)); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(200 * time.Millisecond)
	if _, err := callDelete(t, s, ccurpc.String("MBC766A01F602"), ccurpc.Integer(0)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if n := atomic.LoadInt32(&restarts); n != 1 {
		t.Fatalf("restarts %d", n)
	}
	if c, _ := config.Load(path); len(c.Devices) != 0 {
		t.Fatalf("devices left %+v", c.Devices)
	}
	if p, _ := config.LoadPending(path); len(p) != 4 {
		t.Fatalf("pending %v", p)
	}
}

// Concurrent deletions and saves (lock, load, change, write as the config
// tool does) never lose a change.
func TestConcurrentDeletesAndSavesKeepConsistency(t *testing.T) {
	s, path := deleteTestService(t)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := s.deleteFromConfig("MBC03D001F601"); err != nil {
				t.Error(err)
			}
		}()
		go func(i int) {
			defer wg.Done()
			unlock, err := config.LockConfig(path)
			if err != nil {
				t.Error(err)
				return
			}
			defer unlock()
			c, err := config.Load(path)
			if err != nil {
				t.Error(err)
				return
			}
			for j := range c.Devices {
				if c.Devices[j].ID == "a" {
					c.Devices[j].Name = "A saved"
				}
			}
			if err := config.WriteAtomic(path, c); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	c, err := config.Load(path)
	if err != nil || len(c.Devices) != 1 || c.Devices[0].ID != "a" || c.Devices[0].Name != "A saved" || c.Devices[0].CCUAddress != "MBC03CF01F601" {
		t.Fatalf("config %+v err %v", c, err)
	}
	if p, _ := config.LoadPending(path); len(p) != 1 || p[0] != "MBC03D001F601" {
		t.Fatalf("pending %v", p)
	}
}

// Deleted from the file but still served by this process: the entry stays
// until the next start, which then removes the CCU object.
func TestPendingKeptWhileStillRunning(t *testing.T) {
	s, path := deleteTestService(t)
	s.announced = map[string]bool{"MBC03CF01F601": true, "MBC03D001F601": true}
	if _, err := s.deleteFromConfig("MBC03D001F601"); err != nil {
		t.Fatal(err)
	}
	rega := &fakeReGa{}
	srv := rega.server(t)
	defer srv.Close()
	s.rega = ccurpc.Client{URL: srv.URL}
	if left := s.processPending(context.Background(), "1148"); left != 0 {
		t.Fatalf("left %d (must not retry in a loop)", left)
	}
	if c := rega.called(); len(c) != 0 {
		t.Fatalf("running device deleted in the CCU: %v", c)
	}
	if p, _ := config.LoadPending(path); len(p) != 1 || p[0] != "MBC03D001F601" {
		t.Fatalf("pending lost: %v", p)
	}
	// next process: catalog built from the saved file
	next := newDeleteService(path, "", map[string]bool{"MBC03CF01F601": true})
	next.rega = s.rega
	if left := next.processPending(context.Background(), "1148"); left != 0 {
		t.Fatalf("left %d", left)
	}
	if c := rega.called(); len(c) != 1 || c[0] != "MBC03D001F601" {
		t.Fatalf("calls %v", c)
	}
	if p, _ := config.LoadPending(path); len(p) != 0 {
		t.Fatalf("pending %v", p)
	}
}

// A save during a blocked ReGa call is not held up by the deletion.
func TestSaveNotBlockedDuringReGaCall(t *testing.T) {
	s, path := deleteTestService(t)
	addPending(t, path, "MBC766A01F601")
	release := make(chan struct{})
	entered := make(chan struct{})
	rega := &fakeReGa{onCall: func(string) { close(entered); <-release }}
	srv := rega.server(t)
	defer srv.Close()
	s.rega = ccurpc.Client{URL: srv.URL}
	done := make(chan int)
	go func() { done <- s.processPending(context.Background(), "1148") }()
	<-entered
	saved := make(chan error)
	go func() {
		unlock, err := config.LockConfig(path)
		if err == nil {
			unlock()
		}
		saved <- err
	}()
	select {
	case err := <-saved:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("configuration lock held during ReGa call")
	}
	close(release)
	if left := <-done; left != 0 {
		t.Fatalf("left %d", left)
	}
}
