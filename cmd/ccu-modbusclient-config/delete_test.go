// -----------------------------------------------------------------------------
// Projekt:      CCU-ModbusClient
// Datei:        cmd/ccu-modbusclient-config/delete_test.go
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
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WolfHenk/CCU-ModbusClient/internal/config"
)

const twoDevices = `{"schema":2,"devices":[` +
	`{"id":"a","name":"A","enabled":true,"host":"192.168.3.207","port":502,"unit_id":1,"timeout_ms":1500,"registers":[]},` +
	`{"id":"b","name":"B","enabled":true,"host":"192.168.3.208","port":502,"unit_id":1,"timeout_ms":1500,"registers":[]}]}`

func TestWriteRecordsRemovedDeviceAsPending(t *testing.T) {
	t.Setenv("CCU_MODBUSCLIENT_CONFIG_TEST", "1")
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"schema":2,"devices":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"write", path}, strings.NewReader(twoDevices), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if p, _ := config.LoadPending(path); len(p) != 0 {
		t.Fatalf("adding devices must not record deletions: %v", p)
	}
	// Remove B, keep A with its identity, as the WebUI sends it.
	var out bytes.Buffer
	keepA := `{"schema":2,"devices":[{"id":"a","name":"A","enabled":true,"host":"192.168.3.207","port":502,"unit_id":1,"ccu_address":"MBC03CF01F601","timeout_ms":1500,"registers":[]}]}`
	if err := run([]string{"write", path}, strings.NewReader(keepA), &out); err != nil {
		t.Fatal(err)
	}
	p, err := config.LoadPending(path)
	if err != nil || len(p) != 1 || p[0] != "MBC03D001F601" {
		t.Fatalf("pending %v err %v", p, err)
	}
	after, _ := config.Load(path)
	if len(after.Devices) != 1 || after.Devices[0].CCUAddress != "MBC03CF01F601" {
		t.Fatalf("remaining device changed: %+v", after.Devices)
	}
	// Saving the same set again records nothing new.
	if err := run([]string{"write", path}, strings.NewReader(keepA), &out); err != nil {
		t.Fatal(err)
	}
	if p, _ := config.LoadPending(path); len(p) != 1 {
		t.Fatalf("pending grew: %v", p)
	}
}

func TestWriteRejectsDeviceDeletedMeanwhile(t *testing.T) {
	t.Setenv("CCU_MODBUSCLIENT_CONFIG_TEST", "1")
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"schema":2,"devices":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	// A page loaded before the CCU deleted device "b" sends it back with its address.
	stale := `{"schema":2,"devices":[{"id":"b","name":"B","enabled":true,"host":"192.168.3.208","port":502,"unit_id":1,"ccu_address":"MBC03D001F601","timeout_ms":1500,"registers":[]}]}`
	if err := run([]string{"write", path}, strings.NewReader(stale), &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "deleted meanwhile") {
		t.Fatalf("stale device accepted: %v", err)
	}
	if c, _ := config.Load(path); len(c.Devices) != 0 {
		t.Fatal("configuration changed")
	}
}

func TestWriteRejectsAddressReassignment(t *testing.T) {
	t.Setenv("CCU_MODBUSCLIENT_CONFIG_TEST", "1")
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"schema":2,"devices":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"write", path}, strings.NewReader(twoDevices), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	// One save: B deleted, new device C with B's endpoint (would get B's address).
	swap := `{"schema":2,"devices":[` +
		`{"id":"a","name":"A","enabled":true,"host":"192.168.3.207","port":502,"unit_id":1,"ccu_address":"MBC03CF01F601","timeout_ms":1500,"registers":[]},` +
		`{"id":"c","name":"C","enabled":true,"host":"192.168.3.208","port":502,"unit_id":1,"timeout_ms":1500,"registers":[]}]}`
	if err := run([]string{"write", path}, strings.NewReader(swap), &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "reassigned in one save") {
		t.Fatalf("reassignment accepted: %v", err)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("configuration changed")
	}
	if p, _ := config.LoadPending(path); len(p) != 0 {
		t.Fatalf("pending written by rejected save: %v", p)
	}
	// Delete B properly, then try to re-add the endpoint while its removal is pending.
	keepA := `{"schema":2,"devices":[{"id":"a","name":"A","enabled":true,"host":"192.168.3.207","port":502,"unit_id":1,"ccu_address":"MBC03CF01F601","timeout_ms":1500,"registers":[]}]}`
	if err := run([]string{"write", path}, strings.NewReader(keepA), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"write", path}, strings.NewReader(swap), &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "pending CCU removal") {
		t.Fatalf("pending address reassigned: %v", err)
	}
	// After the CCU removal is done, the endpoint can be added again.
	if err := config.RemovePending(path, "MBC03D001F601"); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"write", path}, strings.NewReader(swap), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
}
