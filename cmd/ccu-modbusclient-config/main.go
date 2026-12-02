// -----------------------------------------------------------------------------
// Projekt:      CCU-ModbusClient
// Datei:        cmd/ccu-modbusclient-config/main.go
// Ersteller:    Wolfram Henkel
// Datum:        05. Nov. 2026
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

package main

import (
	"encoding/json"
	"fmt"
	"github.com/WolfHenk/CCU-ModbusClient/internal/ccurpc"
	"github.com/WolfHenk/CCU-ModbusClient/internal/config"
	"github.com/WolfHenk/CCU-ModbusClient/internal/engine"
	"io"
	"os"
	"path/filepath"
)

var version = "0.3.11"

func main() {
	if len(os.Args) == 2 && os.Args[1] == "-version" {
		fmt.Println(version)
		return
	}
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(args []string, stdin io.Reader, stdout io.Writer) error {
	// Test requests are read-only: only a user-clicked Test button invokes
	// an isolated Modbus/TCP connection; the service configuration is untouched.
	if len(args) == 1 && (args[0] == "test_connection" || args[0] == "test_register") {
		body, err := io.ReadAll(io.LimitReader(stdin, 1048577))
		if err != nil {
			return err
		}
		if len(body) > 1048576 {
			return fmt.Errorf("test request exceeds 1 MiB")
		}
		var req struct {
			Device   config.Device   `json:"device"`
			Register config.Register `json:"register"`
		}
		if args[0] == "test_connection" {
			if err := json.Unmarshal(body, &req.Device); err != nil {
				return err
			}
			result := engine.TestConnection(req.Device)
			return json.NewEncoder(stdout).Encode(result)
		}
		if err := json.Unmarshal(body, &req); err != nil {
			return err
		}
		result := engine.TestRegister(req.Device, req.Register)
		return json.NewEncoder(stdout).Encode(result)
	}
	// adopt-channels CONFIG REFERENCE: one-off repair after channels were
	// renumbered by a version before stable channel numbers. Registers take
	// the channel numbers they have in REFERENCE (an older copy of the
	// configuration); registers not in it are numbered after them.
	reference := ""
	if len(args) == 3 && args[0] == "adopt-channels" {
		reference, args = args[2], args[:2]
	}
	if len(args) != 2 {
		return fmt.Errorf("usage: ccu-modbusclient-config read|write /absolute/path/config.json | adopt-channels /absolute/path/config.json reference.json")
	}
	action, path := args[0], args[1]
	if path != "/usr/local/etc/config/addons/ccu-modbusclient/config.json" && os.Getenv("CCU_MODBUSCLIENT_CONFIG_TEST") == "" {
		return fmt.Errorf("configuration path must belong to CCU-ModbusClient")
	}
	// Refuse symlinks in both the target file and its parents; a
	// redirected persistent directory must never write another add-on.
	for at := filepath.Clean(path); ; at = filepath.Dir(at) {
		info, err := os.Lstat(at)
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("configuration path contains symlink: %s", at)
		}
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if at == "/" {
			break
		}
	}
	switch action {
	case "read":
		cfg, err := config.Load(path)
		if err != nil {
			return err
		}
		return json.NewEncoder(stdout).Encode(cfg)
	case "write":
		reader := io.LimitReader(stdin, 1048577)
		body, err := io.ReadAll(reader)
		if err != nil {
			return err
		}
		if len(body) > 1048576 {
			return fmt.Errorf("configuration exceeds 1 MiB")
		}
		var cfg config.Config
		if err := json.Unmarshal(body, &cfg); err != nil {
			return err
		}
		config.ApplyDefaults(&cfg)
		if errs := config.Validate(&cfg); len(errs) > 0 {
			return errs[0]
		}
		// The daemon also changes this file (CCU deleteDevice): one writer at a time.
		unlock, err := config.LockConfig(path)
		if err != nil {
			return err
		}
		defer unlock()
		// Preserve identities supplied for existing devices; replacing one requires an explicit decision.
		old, err := config.Load(path)
		if err != nil {
			return err
		}
		ids := map[string]string{}
		for _, d := range old.Devices {
			ids[d.ID] = d.CCUAddress
		}
		// A device that carries a CCU address but is no longer in the saved
		// file was deleted meanwhile (e.g. in the CCU). A page loaded before
		// that must not bring it back.
		for _, d := range cfg.Devices {
			if _, ok := ids[d.ID]; !ok && d.CCUAddress != "" {
				return fmt.Errorf("device %s was deleted meanwhile; reload the page", d.ID)
			}
		}
		assigned, _, err := ccurpc.AllocateClientSerials(&cfg)
		if err != nil {
			return err
		}
		for _, d := range assigned.Devices {
			if before, ok := ids[d.ID]; ok && before != "" && d.CCUAddress != before {
				return fmt.Errorf("device %s: changing serial is prohibited", d.ID)
			}
		}
		// The CCU identity belongs to one device ID. A new device must not
		// take over the address of a device deleted in the same save, nor
		// one whose CCU object is still to be removed: the CCU would keep
		// the old object (programs, links) for a different device.
		oldByAddr := map[string]string{}
		for _, d := range old.Devices {
			if d.CCUAddress != "" {
				oldByAddr[d.CCUAddress] = d.ID
			}
		}
		pending, err := config.LoadPending(path)
		if err != nil {
			return err
		}
		isPending := map[string]bool{}
		for _, a := range pending {
			isPending[a] = true
		}
		for _, d := range assigned.Devices {
			if d.CCUAddress == "" {
				continue
			}
			if prev, ok := oldByAddr[d.CCUAddress]; ok && prev != d.ID {
				return fmt.Errorf("address %s reassigned in one save: device %s replaces deleted %s", d.CCUAddress, d.ID, prev)
			}
			if _, ok := oldByAddr[d.CCUAddress]; !ok && isPending[d.CCUAddress] {
				return fmt.Errorf("address %s awaits CCU removal: pending CCU removal", d.CCUAddress)
			}
		}
		// Devices removed by this save: their CCU objects are deleted by the
		// daemon after its next start. Recorded before the configuration is
		// written; an address that is still configured is ignored there.
		keep := config.DeviceAddresses(assigned)
		var removed []string
		for a := range config.DeviceAddresses(old) {
			if !keep[a] {
				removed = append(removed, a)
			}
		}
		if len(removed) > 0 {
			if err := config.AddPending(path, removed...); err != nil {
				return fmt.Errorf("record deleted devices: %w", err)
			}
		}
		// CCU channel numbers come from the saved file, never from the page
		config.AssignChannels(assigned, old)
		if err := config.WriteAtomic(path, assigned); err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, "OK")
		return err
	case "adopt-channels":
		if reference == "" {
			return fmt.Errorf("adopt-channels needs a reference configuration")
		}
		cur, err := config.Load(path)
		if err != nil {
			return err
		}
		ref, err := config.Load(reference)
		if err != nil {
			return fmt.Errorf("reference: %w", err)
		}
		known := map[string]bool{}
		for _, d := range ref.Devices {
			known[d.ID] = true
		}
		before := map[string]int{}
		for _, d := range cur.Devices {
			if !known[d.ID] {
				return fmt.Errorf("device %s is not in the reference", d.ID)
			}
			for _, r := range d.Registers {
				before[d.ID+"/"+r.ID] = r.Channel
			}
		}
		config.AssignChannels(cur, ref)
		if err := config.WriteAtomic(path, cur); err != nil {
			return err
		}
		type change struct {
			Device   string `json:"device"`
			Register string `json:"register"`
			Name     string `json:"name"`
			From     int    `json:"from"`
			To       int    `json:"to"`
		}
		changes := []change{}
		for _, d := range cur.Devices {
			for _, r := range d.Registers {
				if b := before[d.ID+"/"+r.ID]; b != r.Channel {
					changes = append(changes, change{d.ID, r.ID, r.Name, b, r.Channel})
				}
			}
		}
		return json.NewEncoder(stdout).Encode(changes)
	default:
		return fmt.Errorf("unknown action")
	}
}
