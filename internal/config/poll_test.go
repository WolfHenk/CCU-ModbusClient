// -----------------------------------------------------------------------------
// Projekt:      CCU-ModbusClient
// Datei:        internal/config/poll_test.go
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

package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func pollReg() Register {
	return Register{ID: "r", Name: "R", Enabled: true, Type: "coil", DataType: "bool", CoilDirection: "input", Address: 1}
}

// Legacy whole-second files load, validate and are written back byte-identical
// in their interval fields; no poll_ms appears.
func TestPollLegacySecondsUnchanged(t *testing.T) {
	for _, sec := range []int{1, 2, 10, 120, 86400} {
		r := pollReg()
		r.PollSeconds = sec
		c := &Config{Devices: []Device{{ID: "d", Name: "D", Enabled: true, Host: "127.0.0.1", UnitID: 1, CCUAddress: "MBC000000F001", Registers: []Register{r}}}}
		ApplyDefaults(c)
		got := c.Devices[0].Registers[0]
		if got.PollSeconds != sec || got.PollMS != 0 {
			t.Fatalf("%d s -> %+v", sec, got)
		}
		if err := ValidateRegister(got); err != nil {
			t.Fatalf("%d s: %v", sec, err)
		}
		if got.PollInterval() != time.Duration(sec)*time.Second {
			t.Fatalf("%d s interval %v", sec, got.PollInterval())
		}
		b, _ := json.Marshal(got)
		if strings.Contains(string(b), "poll_ms") {
			t.Fatalf("legacy register gained poll_ms: %s", b)
		}
	}
}

func TestPollFastIntervalsNormalizeAndValidate(t *testing.T) {
	cases := []struct{ ms, wantMS, wantSec int }{
		{100, 100, 1}, {250, 250, 1}, {500, 500, 1}, {1000, 0, 1}, {1500, 1500, 2}, {2000, 0, 2}, {86400000, 0, 86400},
	}
	for _, tc := range cases {
		r := pollReg()
		r.PollMS = tc.ms
		NormalizePoll(&r)
		if r.PollMS != tc.wantMS || r.PollSeconds != tc.wantSec {
			t.Fatalf("%d ms -> ms=%d s=%d", tc.ms, r.PollMS, r.PollSeconds)
		}
		if err := ValidateRegister(r); err != nil {
			t.Fatalf("%d ms: %v", tc.ms, err)
		}
		if r.PollInterval() != time.Duration(tc.ms)*time.Millisecond {
			t.Fatalf("%d ms interval %v", tc.ms, r.PollInterval())
		}
		NormalizePoll(&r) // idempotent
		if r.PollMS != tc.wantMS || r.PollSeconds != tc.wantSec {
			t.Fatalf("%d ms not idempotent", tc.ms)
		}
	}
}

func TestPollInvalidRejected(t *testing.T) {
	bad := []Register{}
	for _, v := range [][2]int{{0, 0}, {-1, 0}, {86401, 0}, {1, -100}, {1, 99}, {1, 1}, {86401, 86400001}, {2, 100}, {1, 1500}} {
		r := pollReg()
		r.PollSeconds, r.PollMS = v[0], v[1]
		bad = append(bad, r)
	}
	for _, r := range bad {
		if err := ValidateRegister(r); err == nil {
			t.Fatalf("accepted poll_seconds=%d poll_ms=%d", r.PollSeconds, r.PollMS)
		}
	}
}

// A 2 s file must never become 2 ms and vice versa, through a full
// Load/WriteAtomic cycle.
func TestPollFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "c.json")
	src := `{"schema":2,"devices":[{"id":"d","name":"D","enabled":true,"host":"127.0.0.1","port":502,"unit_id":1,"ccu_address":"MBC000000F001","timeout_ms":1500,"registers":[` +
		`{"id":"a","name":"A","enabled":true,"type":"coil","coil_direction":"input","address":1,"datatype":"bool","poll_seconds":2},` +
		`{"id":"b","name":"B","enabled":true,"type":"coil","coil_direction":"input","address":2,"datatype":"bool","poll_seconds":1,"poll_ms":100},` +
		`{"id":"c","name":"C","enabled":true,"type":"coil","coil_direction":"input","address":3,"datatype":"bool","poll_seconds":120}]}]}`
	if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(p, c); err != nil {
		t.Fatal(err)
	}
	c2, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	want := []time.Duration{2 * time.Second, 100 * time.Millisecond, 120 * time.Second}
	for i, r := range c2.Devices[0].Registers {
		if r.PollInterval() != want[i] {
			t.Fatalf("register %s: %v want %v", r.ID, r.PollInterval(), want[i])
		}
	}
	if m := MinPollInterval(c2); m != 100*time.Millisecond {
		t.Fatalf("min %v", m)
	}
	// An older version (0.3.8) only reads poll_seconds: it must find a valid value.
	var old struct {
		Devices []struct {
			Registers []struct {
				PollSeconds int `json:"poll_seconds"`
			} `json:"registers"`
		} `json:"devices"`
	}
	b, _ := os.ReadFile(p)
	_ = json.Unmarshal(b, &old)
	for _, r := range old.Devices[0].Registers {
		if r.PollSeconds < 1 {
			t.Fatalf("legacy reader sees poll_seconds %d", r.PollSeconds)
		}
	}
}

// Test the actual load/save entry points: ValidateRegister alone cannot
// detect a contradictory pair after ApplyDefaults has normalized it.
func TestPollContradictionRejectedBeforeNormalization(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "contradictory.json")
	original := `{"schema":2,"devices":[{"id":"d","name":"D","enabled":true,"host":"127.0.0.1","port":502,"unit_id":1,"ccu_address":"MBC000000F001","timeout_ms":1500,"registers":[{"id":"a","name":"A","enabled":true,"type":"coil","coil_direction":"input","address":1,"datatype":"bool","poll_seconds":2,"poll_ms":100}]}]}`
	if err := os.WriteFile(p, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); err == nil || !strings.Contains(err.Error(), "passt nicht") {
		t.Fatalf("Load accepted contradictory poll values: %v", err)
	}
	var c Config
	if err := json.Unmarshal([]byte(original), &c); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(p, &c); err == nil || !strings.Contains(err.Error(), "passt nicht") {
		t.Fatalf("WriteAtomic accepted contradictory poll values: %v", err)
	}
	b, err := os.ReadFile(p)
	if err != nil || string(b) != original {
		t.Fatalf("rejected write changed file: %v", err)
	}
}
