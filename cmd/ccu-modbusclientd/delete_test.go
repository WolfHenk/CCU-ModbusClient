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
	"testing"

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
	return &deleteService{configPath: path}, path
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
	mu    sync.Mutex
	calls []string
	fail  bool
}

func (f *fakeReGa) server(t *testing.T) *httptest.Server {
	h := ccurpc.NewHandler()
	if err := h.Register("deleteDevices", func(args []ccurpc.Value) (ccurpc.Value, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if len(args) != 2 || args[0].Text != "1148" || len(args[1].Array) != 1 {
			return ccurpc.Value{}, errors.New("bad args")
		}
		f.calls = append(f.calls, args[1].Array[0].Text)
		if f.fail {
			return ccurpc.Value{}, errors.New("rega down")
		}
		return ccurpc.String(""), nil
	}); err != nil {
		t.Fatal(err)
	}
	return httptest.NewServer(h)
}

func TestProcessPending(t *testing.T) {
	s, path := deleteTestService(t)
	unlock, _ := config.LockConfig(path)
	if err := config.AddPending(path, "MBC03D001F601", "MBC766A01F601", "MBC03CF01F601"); err != nil {
		t.Fatal(err)
	}
	unlock()
	rega := &fakeReGa{fail: true}
	srv := rega.server(t)
	defer srv.Close()
	s.rega = ccurpc.Client{URL: srv.URL}
	configured := map[string]bool{"MBC03CF01F601": true}
	// ReGa failure: nothing is lost, the configured address is dropped without a call.
	s.processPending(context.Background(), "1148", configured)
	if p, _ := config.LoadPending(path); len(p) != 2 {
		t.Fatalf("after failure pending %v", p)
	}
	for _, c := range rega.calls {
		if c == "MBC03CF01F601" {
			t.Fatal("configured device deleted in CCU")
		}
	}
	rega.fail = false
	s.processPending(context.Background(), "1148", configured)
	if p, _ := config.LoadPending(path); len(p) != 0 {
		t.Fatalf("pending left %v", p)
	}
	if _, err := os.Stat(config.PendingPath(path)); !os.IsNotExist(err) {
		t.Fatal("empty pending file not removed")
	}
	// Nothing pending: no call at all.
	n := len(rega.calls)
	s.processPending(context.Background(), "1148", configured)
	if len(rega.calls) != n {
		t.Fatal("call without pending address")
	}
}
