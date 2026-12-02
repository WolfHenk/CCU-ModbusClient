// -----------------------------------------------------------------------------
// Projekt:      CCU-ModbusClient
// Datei:        internal/config/pending.go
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
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
)

// Explicitly deleted devices whose CCU (ReGa) objects still have to be
// removed. Only two places add addresses: saving a configuration without a
// device that had a CCU address, and the CCU's own deleteDevice call. The
// list is never derived from unreachable devices or an empty device list.
const pendingName = "pending-ccu-delete.json"
const lockName = ".config.lock"

type pendingFile struct {
	Addresses []string `json:"addresses"`
}

// PendingPath is the pending list next to the configuration file.
func PendingPath(configPath string) string {
	return filepath.Join(filepath.Dir(configPath), pendingName)
}

// ValidDeviceAddress accepts only a CCU-ModbusClient device address
// (MBC + 10 or 11 characters, no channel part).
func ValidDeviceAddress(a string) bool {
	if !strings.HasPrefix(a, "MBC") || (len(a) != 13 && len(a) != 14) {
		return false
	}
	for i := 3; i < len(a); i++ {
		c := a[i]
		if !(c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') {
			return false
		}
	}
	return true
}

// LockConfig serializes configuration changes of the WebUI tool and the
// daemon. The returned function releases the lock.
func LockConfig(configPath string) (func(), error) {
	dir := filepath.Dir(configPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, lockName), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}

// LoadPending returns the pending addresses; a missing file is an empty list.
func LoadPending(configPath string) ([]string, error) {
	b, err := os.ReadFile(PendingPath(configPath))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var p pendingFile
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("%s: %w", pendingName, err)
	}
	out := make([]string, 0, len(p.Addresses))
	for _, a := range p.Addresses {
		if ValidDeviceAddress(a) {
			out = append(out, a)
		}
	}
	return out, nil
}

// AddPending adds addresses (deduplicated, sorted). Caller holds LockConfig.
func AddPending(configPath string, addrs ...string) error {
	cur, err := LoadPending(configPath)
	if err != nil {
		return err
	}
	set := map[string]bool{}
	for _, a := range cur {
		set[a] = true
	}
	changed := false
	for _, a := range addrs {
		if !ValidDeviceAddress(a) {
			return fmt.Errorf("invalid device address %q", a)
		}
		if !set[a] {
			set[a] = true
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return writePending(configPath, set)
}

// RemovePending drops addresses. Caller holds LockConfig.
func RemovePending(configPath string, addrs ...string) error {
	cur, err := LoadPending(configPath)
	if err != nil {
		return err
	}
	set := map[string]bool{}
	for _, a := range cur {
		set[a] = true
	}
	changed := false
	for _, a := range addrs {
		if set[a] {
			delete(set, a)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	if len(set) == 0 {
		if err := os.Remove(PendingPath(configPath)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	return writePending(configPath, set)
}

func writePending(configPath string, set map[string]bool) error {
	p := pendingFile{Addresses: make([]string, 0, len(set))}
	for a := range set {
		p.Addresses = append(p.Addresses, a)
	}
	sort.Strings(p.Addresses)
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	dir := filepath.Dir(configPath)
	f, err := os.CreateTemp(dir, ".pending-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, PendingPath(configPath))
}

// DeviceAddresses returns the CCU addresses present in a configuration.
func DeviceAddresses(c *Config) map[string]bool {
	out := map[string]bool{}
	if c == nil {
		return out
	}
	for _, d := range c.Devices {
		if a := strings.TrimSpace(d.CCUAddress); a != "" {
			out[a] = true
		}
	}
	return out
}
