// -----------------------------------------------------------------------------
// Projekt:      CCU-ModbusClient
// Datei:        cmd/ccu-modbusclientd/delete.go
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

package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/WolfHenk/CCU-ModbusClient/internal/ccurpc"
	"github.com/WolfHenk/CCU-ModbusClient/internal/config"
)

// Device deletion in both directions:
//
//   - CCU -> add-on: the WebUI (or DevConfig) calls deleteDevice(address,
//     flags) on this interface. The device leaves the persistent
//     configuration, its address goes to the pending list and the service
//     restarts, so polling, catalog and write routes are rebuilt from the
//     saved file.
//   - add-on -> CCU: saving the configuration without a device records its
//     address in the pending list (ccu-modbusclient-config).
//
// After every ReGa registration the pending list is worked off with ReGa's
// deleteDevices callback. A failure keeps the address for the next start.
// Nothing is ever deleted because a device is unreachable or a list is empty.

type deleteService struct {
	configPath string
	restartCmd string        // rc.d script; empty: no self restart (tests)
	restartIn  time.Duration // delay so the RPC answer reaches the caller
	rega       ccurpc.Client
}

// handleDeleteDevice implements the interface method deleteDevice.
func (s *deleteService) register(h *ccurpc.Handler) error {
	return h.Register("deleteDevice", func(args []ccurpc.Value) (ccurpc.Value, error) {
		if len(args) < 1 || len(args) > 2 || args[0].Kind != "string" {
			return ccurpc.Value{}, errors.New("deleteDevice requires device address and optional flags")
		}
		if len(args) == 2 && args[1].Kind != "int" {
			return ccurpc.Value{}, errors.New("deleteDevice flags must be integer")
		}
		address := strings.TrimSpace(args[0].Text)
		if !config.ValidDeviceAddress(address) {
			// Channels and foreign addresses are never deleted.
			return ccurpc.Value{}, fmt.Errorf("not a CCU-ModbusClient device address: %q", address)
		}
		// Flags (reset, force, defer) do not apply to Modbus devices: the
		// deletion is always immediate and needs no reachable device.
		removed, err := s.deleteFromConfig(address)
		if err != nil {
			log.Printf("deleteDevice %s failed: %v", address, err)
			return ccurpc.Value{}, fmt.Errorf("deleteDevice %s: %w", address, err)
		}
		if removed != "" {
			log.Printf("deleteDevice %s: device %q removed from configuration", address, removed)
		} else {
			log.Printf("deleteDevice %s: not configured, CCU object will be removed", address)
		}
		s.scheduleRestart()
		return ccurpc.Boolean(true), nil
	})
}

// deleteFromConfig removes the device with this CCU address and records the
// address as pending. Returns the removed device name ("" if not configured).
func (s *deleteService) deleteFromConfig(address string) (string, error) {
	unlock, err := config.LockConfig(s.configPath)
	if err != nil {
		return "", err
	}
	defer unlock()
	cfg, err := config.Load(s.configPath)
	if err != nil {
		return "", err
	}
	name := ""
	kept := cfg.Devices[:0:0]
	for _, d := range cfg.Devices {
		if strings.TrimSpace(d.CCUAddress) == address {
			name = d.Name
			continue
		}
		kept = append(kept, d)
	}
	// Pending first: if writing the configuration fails, the address is
	// still configured and the pending entry is dropped at the next start.
	if err := config.AddPending(s.configPath, address); err != nil {
		return "", err
	}
	if name != "" {
		cfg.Devices = kept
		if err := config.WriteAtomic(s.configPath, cfg); err != nil {
			return "", err
		}
	}
	return name, nil
}

func (s *deleteService) scheduleRestart() {
	if s.restartCmd == "" {
		return
	}
	go func() {
		time.Sleep(s.restartIn)
		cmd := exec.Command(s.restartCmd, "restart")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
		if err := cmd.Start(); err != nil {
			log.Printf("restart after deleteDevice: %v", err)
			return
		}
		_ = cmd.Process.Release()
	}()
}

// processPending removes pending devices from ReGa. configured holds the
// addresses of the running configuration: such an address was added again
// and is only dropped from the list, never deleted.
func (s *deleteService) processPending(ctx context.Context, interfaceID string, configured map[string]bool) {
	pending, err := config.LoadPending(s.configPath)
	if err != nil {
		log.Printf("pending CCU deletions: %v", err)
		return
	}
	for _, a := range pending {
		if !configured[a] {
			cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			_, err := s.rega.Call(cctx, "deleteDevices", ccurpc.String(interfaceID), ccurpc.Array(ccurpc.String(a)))
			cancel()
			if err != nil {
				log.Printf("CCU deletion of %s failed, retried at next start: %v", a, err)
				continue
			}
			log.Printf("device %s removed from the CCU", a)
		} else {
			log.Printf("pending CCU deletion %s dropped: device is configured again", a)
		}
		// The ReGa call runs without the lock (ReGa calls back into this
		// daemon); only the list update is serialized.
		if err := s.dropPending(a); err != nil {
			log.Printf("pending CCU deletions: %v", err)
		}
	}
}

func (s *deleteService) dropPending(a string) error {
	unlock, err := config.LockConfig(s.configPath)
	if err != nil {
		return err
	}
	defer unlock()
	return config.RemovePending(s.configPath, a)
}

func defaultRestartCmd() string {
	const rc = "/usr/local/etc/config/rc.d/ccu-modbusclient"
	if fi, err := os.Stat(rc); err == nil && fi.Mode().IsRegular() {
		return rc
	}
	return ""
}
