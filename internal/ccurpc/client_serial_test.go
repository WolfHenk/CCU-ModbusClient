// -----------------------------------------------------------------------------
// Projekt:      CCU-ModbusClient
// Datei:        internal/ccurpc/client_serial_test.go
// Ersteller:    Wolfram Henkel
// Datum:        05. Nov. 2026
// Version:      0.3.0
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
	"testing"

	"github.com/WolfHenk/CCU-ModbusClient/internal/config"
)

func TestClientSerial(t *testing.T) {
	for _, tc := range []struct {
		ip         string
		port, unit int
		want       string
	}{
		{"192.168.3.207", 502, 1, "MBC03CF01F601"},
		{"192.0.2.200", 502, 255, "MBC02C801F6FF"},
		{"10.0.0.0", 1, 0, "MBC0000000100"},
		{"10.0.255.255", 65535, 255, "MBCFFFFFFFFFF"},
	} {
		got, err := ClientSerial(tc.ip, tc.port, tc.unit)
		if err != nil || got != tc.want || len(got) != 13 {
			t.Errorf("%s:%d/%d: got %q err %v want %q", tc.ip, tc.port, tc.unit, got, err, tc.want)
		}
	}
}
func TestClientSerialRejectsInvalid(t *testing.T) {
	for _, tc := range []struct {
		ip         string
		port, unit int
	}{{"::1", 502, 1}, {"192.168.3", 502, 1}, {"-bad.example", 502, 1}, {"a..b", 502, 1}, {" host.example", 502, 1}, {"host_name.example", 502, 1}, {"", 502, 1}, {"fronius.local", 0, 1}, {"192.168.1.2", 0, 1}, {"192.168.1.2", 65536, 1}, {"192.168.1.2", 502, -1}, {"192.168.1.2", 502, 256}} {
		if got, err := ClientSerial(tc.ip, tc.port, tc.unit); err == nil {
			t.Errorf("accepted %q: %s", tc.ip, got)
		}
	}
}

func TestClientSerialHostName(t *testing.T) {
	a, err := ClientSerial("Fronius.Example.cc", 502, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 13 || a[:3] != "MBC" || a[7:] != "01F601" {
		t.Fatalf("unexpected format %q", a)
	}
	for _, v := range []string{"fronius.example.cc", "FRONIUS.EXAMPLE.CC."} {
		b, err := ClientSerial(v, 502, 1)
		if err != nil || b != a {
			t.Fatalf("%q: got %q err %v, want %q", v, b, err, a)
		}
	}
	if c, _ := ClientSerial("fronius2.example.cc", 502, 1); c == a {
		t.Fatalf("different host names gave same serial %q", c)
	}
	// Golden value: the identity must never change between versions.
	if a != "MBC86E101F601" {
		t.Fatalf("host name serial %q, want MBC86E101F601", a)
	}
}

func TestHostNameDeviceAllocatesAndCatalogs(t *testing.T) {
	cfg := &config.Config{Devices: []config.Device{
		{ID: "ip", Enabled: true, Host: "192.168.3.207", Port: 502, UnitID: 1},
		{ID: "name", Enabled: true, Host: "fronius.example.cc", Port: 502, UnitID: 1},
	}}
	got, changed, err := AllocateClientSerials(cfg)
	if err != nil || !changed {
		t.Fatalf("allocate: changed=%v err=%v", changed, err)
	}
	if got.Devices[0].CCUAddress != "MBC03CF01F601" || got.Devices[1].CCUAddress != "MBC86E101F601" {
		t.Fatalf("addresses %q %q", got.Devices[0].CCUAddress, got.Devices[1].CCUAddress)
	}
	if _, err := CatalogFromClientConfig(got); err != nil {
		t.Fatal(err)
	}
	again, changed, err := AllocateClientSerials(got)
	if err != nil || changed || again.Devices[1].CCUAddress != "MBC86E101F601" {
		t.Fatalf("not stable: changed=%v err=%v", changed, err)
	}
}
