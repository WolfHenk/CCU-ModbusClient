// -----------------------------------------------------------------------------
// Projekt:      CCU-ModbusClient
// Datei:        internal/config/host.go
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

import (
	"net"
	"strings"
)

// ValidHost accepts a literal IPv4 address or a DNS host name (RFC 1123).
// IPv6 literals are not accepted: the CCU identity scheme does not cover them.
func ValidHost(host string) bool {
	if ip := net.ParseIP(host); ip != nil {
		return ip.To4() != nil
	}
	_, ok := NormalizeHostName(host)
	return ok
}

// NormalizeHostName returns the lower-case host name without a trailing dot.
// Labels: 1..63 characters, letters/digits/hyphen, no leading or trailing
// hyphen; total length up to 253. The last label must not be purely numeric,
// so malformed IPv4 addresses such as "192.168.3" are never taken as names.
func NormalizeHostName(host string) (string, bool) {
	if host != strings.TrimSpace(host) {
		return "", false
	}
	name := strings.ToLower(strings.TrimSuffix(host, "."))
	if name == "" || len(name) > 253 {
		return "", false
	}
	labels := strings.Split(name, ".")
	for _, l := range labels {
		if len(l) < 1 || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return "", false
		}
		for i := 0; i < len(l); i++ {
			c := l[i]
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return "", false
			}
		}
	}
	last := labels[len(labels)-1]
	if strings.Trim(last, "0123456789") == "" {
		return "", false
	}
	return name, true
}
