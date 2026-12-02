// -----------------------------------------------------------------------------
// Projekt:      CCU-ModbusClient
// Datei:        internal/ccurpc/client_serial.go
// Ersteller:    Wolfram Henkel
// Datum:        05. Nov. 2026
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

package ccurpc

import (
	"fmt"
	"hash/fnv"
	"net"

	"github.com/WolfHenk/CCU-ModbusClient/internal/config"
)

// ClientSerial derives the new CCU-ModbusClient identity from the Modbus endpoint.
// IPv4:     MBC + penultimate IPv4 octet (2 hex) + final octet (2 hex)
// Hostname: MBC + 16-bit folded FNV-1a of the normalized host name (4 hex)
// both followed by TCP port (4 hex) + unit ID (2 hex), 13 ASCII characters.
// A host name is never resolved here: the identity stays stable when the
// address behind the name changes. Collisions are handled by the allocator.
func ClientSerial(host string, port, unit int) (string, error) {
	if port < 1 || port > 65535 || unit < 0 || unit > 255 {
		return "", fmt.Errorf("invalid Modbus port %d or unit %d", port, unit)
	}
	if ip := net.ParseIP(host); ip != nil {
		v4 := ip.To4()
		if v4 == nil {
			return "", fmt.Errorf("ModbusClient serial requires IPv4 address or host name: %q", host)
		}
		return fmt.Sprintf("MBC%02X%02X%04X%02X", v4[2], v4[3], port, unit), nil
	}
	name, ok := config.NormalizeHostName(host)
	if !ok {
		return "", fmt.Errorf("ModbusClient serial requires IPv4 address or host name: %q", host)
	}
	h := fnv.New32a()
	h.Write([]byte(name))
	sum := h.Sum32()
	return fmt.Sprintf("MBC%04X%04X%02X", uint16(sum^(sum>>16)), port, unit), nil
}
