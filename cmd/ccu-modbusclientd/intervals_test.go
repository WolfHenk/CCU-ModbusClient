// -----------------------------------------------------------------------------
// Projekt:      CCU-ModbusClient
// Datei:        cmd/ccu-modbusclientd/intervals_test.go
// Ersteller:    Wolfram Henkel
// Datum:        28. Nov. 2026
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

package main

import (
	"testing"
	"time"

	"github.com/WolfHenk/CCU-ModbusClient/internal/config"
)

func TestSnapshotAndPumpFollowFastestRegister(t *testing.T) {
	mk := func(ms []int, enabled bool) *config.Config {
		d := config.Device{Enabled: true}
		for _, m := range ms {
			r := config.Register{Enabled: enabled, PollMS: m}
			config.NormalizePoll(&r)
			d.Registers = append(d.Registers, r)
		}
		return &config.Config{Devices: []config.Device{d}}
	}
	for _, tc := range []struct {
		ms         []int
		on         bool
		snap, pump time.Duration
	}{
		{[]int{10000, 2000}, true, 500 * time.Millisecond, 200 * time.Millisecond}, // as 0.3.8
		{[]int{10000, 100}, true, 100 * time.Millisecond, 100 * time.Millisecond},
		{[]int{250}, true, 250 * time.Millisecond, 200 * time.Millisecond},
		{[]int{100}, false, 500 * time.Millisecond, 200 * time.Millisecond}, // disabled register ignored
		{nil, true, 500 * time.Millisecond, 200 * time.Millisecond},
	} {
		c := mk(tc.ms, tc.on)
		if s, p := snapshotInterval(c), pumpInterval(c); s != tc.snap || p != tc.pump {
			t.Errorf("%v on=%v: snapshot %v pump %v, want %v %v", tc.ms, tc.on, s, p, tc.snap, tc.pump)
		}
	}
}
