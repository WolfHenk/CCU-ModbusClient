// -----------------------------------------------------------------------------
// Projekt:      CCU-ModbusClient
// Datei:        internal/engine/scaled64_ccu_test.go
// Ersteller:    Wolfram Henkel
// Datum:        26. Nov. 2026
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

package engine

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/WolfHenk/CCU-ModbusClient/internal/ccurpc"
	"github.com/WolfHenk/CCU-ModbusClient/internal/config"
	"github.com/WolfHenk/CCU-ModbusClient/internal/model"
)

// The value decoded from the wire and the TYPE advertised to the CCU must
// come from the same rule (config.Register.Exact64) for every 64-bit case.
func TestScaled64ValueMatchesAdvertisedType(t *testing.T) {
	be := func(v uint64) []byte { b := make([]byte, 8); binary.BigEndian.PutUint64(b, v); return b }
	neg := func(v int64) uint64 { return uint64(v) }
	cases := []struct {
		name           string
		dt             string
		wire           uint64
		factor, offset float64
		wantType       string
		wantKind       string
		wantText       string
	}{
		{"uint64 unskaliert", "uint64", 518084, 1, 0, "STRING", "string", "518084"},
		{"uint64 faktor 0 = 1", "uint64", 518084, 0, 0, "STRING", "string", "518084"},
		{"uint64 gross exakt", "uint64", 18446744073709551615, 1, 0, "STRING", "string", "18446744073709551615"},
		{"uint64 x0.01 (Andreas)", "uint64", 518084, 0.01, 0, "FLOAT", "double", "5180.84"},
		{"uint64 null skaliert", "uint64", 0, 0.01, 0, "FLOAT", "double", "0"},
		{"uint64 nur offset", "uint64", 100, 1, -10, "FLOAT", "double", "90"},
		{"int64 negativ unskaliert", "int64", neg(-42), 1, 0, "STRING", "string", "-42"},
		{"int64 negativ x0.1", "int64", neg(-42), 0.1, 0, "FLOAT", "double", "-4.2"},
		{"negativer faktor", "uint64", 100, -0.1, 0, "FLOAT", "double", "-10"},
		{"int64 min exakt", "int64", neg(math.MinInt64), 1, 0, "STRING", "string", "-9223372036854775808"},
		{"int64 min mit offset (float64-gerundet)", "int64", neg(math.MinInt64), 1, 1, "FLOAT", "double", "-9223372036854776000"},
		{"uint64 max x0.001 ohne exponent (float64-gerundet)", "uint64", math.MaxUint64, 0.001, 0, "FLOAT", "double", "18446744073709550"},
		{"ueber 1e6 ohne exponent", "uint64", 123456700, 0.01, 0, "FLOAT", "double", "1234567"},
		{"klein ohne exponent", "uint64", 42, 0.000001, 0, "FLOAT", "double", "0.000042"},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := config.Register{ID: "r", Name: "R", Enabled: true, Type: "input", DataType: tc.dt, Factor: tc.factor, Offset: tc.offset, Channel: 1, PollSeconds: 10}
			raw, val, err := decode(r, be(tc.wire))
			if err != nil {
				t.Fatal(err)
			}
			cfg := &config.Config{Devices: []config.Device{{ID: "d", Enabled: true, CCUAddress: "MBC03C801F601", NextChannel: 2, Registers: []config.Register{r}}}}
			c, err := ccurpc.CatalogFromConfig(cfg)
			if err != nil {
				t.Fatal(err)
			}
			desc, err := c.ParamsetDescription("MBC03C801F601:1", "VALUES")
			if err != nil {
				t.Fatal(err)
			}
			if got := desc.Members["VALUE"].Members["TYPE"].Text; got != tc.wantType {
				t.Fatalf("TYPE %s, erwartet %s", got, tc.wantType)
			}
			st := model.DeviceState{ID: "d", Registers: []model.RegisterState{{ID: "r", Value: model.Value{Quality: model.QualityGood, Raw: raw, Value: val}}}}
			if err := c.ApplySnapshot(cfg, []model.DeviceState{st}); err != nil {
				t.Fatal(err)
			}
			ps, err := c.Paramset("MBC03C801F601:1", "VALUES")
			if err != nil {
				t.Fatal(err)
			}
			v := ps.Members["VALUE"]
			if v.Kind != tc.wantKind || v.Text != tc.wantText {
				t.Fatalf("Fall %d: Wert %s/%q, erwartet %s/%q", i, v.Kind, v.Text, tc.wantKind, tc.wantText)
			}
		})
	}
}

// Scaled 64-bit channels advertise their full engineering range instead of
// the generic +-1e9, so large counters are not outside MIN/MAX.
func TestScaled64AdvertisedRange(t *testing.T) {
	cases := []struct {
		dt             string
		factor, offset float64
		min, max       string
	}{
		{"uint64", 0.01, 0, "0", "184467440737095520"},
		{"uint64", -0.01, 0, "-184467440737095520", "0"},
		{"int64", 1, 5, "-9223372036854776000", "9223372036854776000"},
	}
	for _, tc := range cases {
		r := config.Register{ID: "r", Name: "R", Enabled: true, Type: "input", DataType: tc.dt, Factor: tc.factor, Offset: tc.offset, Channel: 1, PollSeconds: 10}
		cfg := &config.Config{Devices: []config.Device{{ID: "d", Enabled: true, CCUAddress: "MBC03C801F601", NextChannel: 2, Registers: []config.Register{r}}}}
		c, err := ccurpc.CatalogFromConfig(cfg)
		if err != nil {
			t.Fatal(err)
		}
		desc, err := c.ParamsetDescription("MBC03C801F601:1", "VALUES")
		if err != nil {
			t.Fatal(err)
		}
		m := desc.Members["VALUE"].Members
		if m["MIN"].Text != tc.min || m["MAX"].Text != tc.max {
			t.Fatalf("%s x%v+%v: MIN/MAX %s/%s, erwartet %s/%s", tc.dt, tc.factor, tc.offset, m["MIN"].Text, m["MAX"].Text, tc.min, tc.max)
		}
	}
}
