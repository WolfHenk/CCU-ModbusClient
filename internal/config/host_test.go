// -----------------------------------------------------------------------------
// Projekt:      CCU-ModbusClient
// Datei:        internal/config/host_test.go
// Ersteller:    Wolfram Henkel
// Datum:        02. Dez. 2026
// Version:      0.3.10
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

import "testing"

func TestValidHost(t *testing.T) {
	for _, h := range []string{"192.168.3.207", "fronius", "fronius.local", "Host-1.Domain.cc", "host.domain.cc.", "a1.b2.c3d"} {
		if !ValidHost(h) {
			t.Errorf("rejected %q", h)
		}
	}
	for _, h := range []string{"", " host", "host ", "::1", "fe80::1", "192.168.3", "1.2.3.4.5", "-a.b", "a-.b", "a..b", "a_b.c", "host/1", "h:502", "ä.de"} {
		if ValidHost(h) {
			t.Errorf("accepted %q", h)
		}
	}
}

func TestValidateDeviceHostOnlyForEnabled(t *testing.T) {
	d := Device{ID: "d", Name: "n", Host: "not a host", Port: 502, UnitID: 1, TimeoutMS: 1500}
	if errs := ValidateDevice(d); len(errs) != 0 {
		t.Fatalf("disabled device with old host must stay loadable: %v", errs)
	}
	d.Enabled = true
	if errs := ValidateDevice(d); len(errs) == 0 {
		t.Fatal("enabled device with invalid host accepted")
	}
	d.Host = "fronius.example.cc"
	if errs := ValidateDevice(d); len(errs) != 0 {
		t.Fatalf("host name rejected: %v", errs)
	}
}
