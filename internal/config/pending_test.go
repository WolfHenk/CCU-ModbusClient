// -----------------------------------------------------------------------------
// Projekt:      CCU-ModbusClient
// Datei:        internal/config/pending_test.go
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

package config

import (
	"path/filepath"
	"testing"
)

func TestValidDeviceAddress(t *testing.T) {
	for _, a := range []string{"MBC03CF01F601", "MBCa03CF01F601", "MBC86E101F601"} {
		if !ValidDeviceAddress(a) {
			t.Errorf("rejected %q", a)
		}
	}
	for _, a := range []string{"", "MBC", "MBC03CF01F601:1", "NEQ0000000001", "MBC03CF01F60", "MBC03CF01F6012X", "MBC03CF01F6-1"} {
		if ValidDeviceAddress(a) {
			t.Errorf("accepted %q", a)
		}
	}
}

func TestPendingRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if p, err := LoadPending(path); err != nil || len(p) != 0 {
		t.Fatalf("missing file: %v %v", p, err)
	}
	if err := AddPending(path, "MBC03D001F601", "MBC03CF01F601", "MBC03D001F601"); err != nil {
		t.Fatal(err)
	}
	if err := AddPending(path, "bad"); err == nil {
		t.Fatal("invalid address accepted")
	}
	p, _ := LoadPending(path)
	if len(p) != 2 || p[0] != "MBC03CF01F601" || p[1] != "MBC03D001F601" {
		t.Fatalf("pending %v", p)
	}
	if err := RemovePending(path, "MBC03CF01F601", "MBC0000000000"); err != nil {
		t.Fatal(err)
	}
	if p, _ := LoadPending(path); len(p) != 1 || p[0] != "MBC03D001F601" {
		t.Fatalf("after remove %v", p)
	}
}

func TestLockConfigIsExclusive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	unlock, err := LockConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan struct{})
	go func() {
		u, err := LockConfig(path)
		if err == nil {
			u()
		}
		close(got)
	}()
	select {
	case <-got:
		t.Fatal("second lock acquired while first held")
	default:
	}
	unlock()
	<-got
}
