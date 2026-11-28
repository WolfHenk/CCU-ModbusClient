// -----------------------------------------------------------------------------
// Projekt:      CCU-ModbusClient
// Datei:        cmd/ccu-modbusclientd/intervals.go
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
	"time"

	"github.com/WolfHenk/CCU-ModbusClient/internal/config"
)

// snapshotInterval: how often engine values are taken into the RPC catalog.
// Never slower than the fastest register, never faster than 100 ms; the
// previous fixed 500 ms stays the upper bound.
func snapshotInterval(c *config.Config) time.Duration {
	iv := 500 * time.Millisecond
	if m := config.MinPollInterval(c); m > 0 && m < iv {
		iv = m
	}
	if iv < 100*time.Millisecond {
		iv = 100 * time.Millisecond
	}
	return iv
}

// pumpInterval: how often catalog changes are moved to the event queue.
func pumpInterval(c *config.Config) time.Duration {
	iv := 200 * time.Millisecond
	if s := snapshotInterval(c); s < iv {
		iv = s
	}
	return iv
}
