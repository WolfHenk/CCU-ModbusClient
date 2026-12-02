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
	"sync"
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
	rega       ccurpc.Client
	// announced: CCU addresses of the running catalog. ReGa holds these
	// legitimately; they are never deleted.
	announced map[string]bool

	// Restart after CCU deletions: one restart per process, started
	// restartDelay after the last deleteDevice (several deletions in a row
	// lead to a single restart). restartFn nil: no restart (tests).
	restartFn    func() error
	restartDelay time.Duration
	restartCheck time.Duration
	restartMu    sync.Mutex
	restartTimer *time.Timer
	restarting   bool

	// Pending worker: one at a time; a new ReGa registration replaces it.
	workerMu     sync.Mutex
	workerCancel context.CancelFunc
	workerDone   chan struct{}
	backoff      []time.Duration // retry delays while running; last repeats
}

func newDeleteService(configPath, restartCmd string, announced map[string]bool) *deleteService {
	s := &deleteService{
		configPath:   configPath,
		rega:         ccurpc.Client{URL: "http://127.0.0.1:1999/"},
		announced:    announced,
		restartDelay: 2 * time.Second,
		restartCheck: time.Minute,
		backoff:      []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute},
	}
	if restartCmd != "" {
		s.restartFn = func() error {
			cmd := exec.Command(restartCmd, "restart")
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			if err := cmd.Start(); err != nil {
				return err
			}
			return cmd.Process.Release()
		}
	}
	return s
}

// register adds the interface method deleteDevice.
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
	// still configured and the pending entry is dropped by the worker.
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

// scheduleRestart debounces: every call moves the restart; once started,
// later calls do nothing (the new process reads all saved deletions).
func (s *deleteService) scheduleRestart() {
	if s.restartFn == nil {
		return
	}
	s.restartMu.Lock()
	defer s.restartMu.Unlock()
	if s.restarting {
		return
	}
	if s.restartTimer != nil {
		s.restartTimer.Stop()
	}
	s.restartTimer = time.AfterFunc(s.restartDelay, func() {
		s.restartMu.Lock()
		if s.restarting {
			s.restartMu.Unlock()
			return
		}
		s.restarting = true
		s.restartMu.Unlock()
		err := s.restartFn()
		if err != nil {
			log.Printf("restart after deleteDevice failed: %v", err)
		} else {
			// restartFn only knows that the script started. If this
			// process is still alive after restartCheck, the restart did
			// not happen: log it and let the next deleteDevice try again.
			// The saved deletions are safe in any case (next start).
			time.Sleep(s.restartCheck)
			log.Printf("restart after deleteDevice did not stop this process; changes apply at the next start")
		}
		s.restartMu.Lock()
		s.restarting = false
		s.restartMu.Unlock()
	})
}

// startPendingWorker runs (or replaces) the worker for this ReGa interface.
func (s *deleteService) startPendingWorker(parent context.Context, interfaceID string) {
	s.workerMu.Lock()
	defer s.workerMu.Unlock()
	if s.workerCancel != nil {
		s.workerCancel()
		<-s.workerDone
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	s.workerCancel, s.workerDone = cancel, done
	go func() {
		defer close(done)
		s.runPending(ctx, interfaceID)
	}()
}

// runPending works the list off and retries failures with backoff while
// the service runs. It only sends deleteDevices; nothing is announced.
func (s *deleteService) runPending(ctx context.Context, interfaceID string) {
	for attempt := 0; ; attempt++ {
		left := s.processPending(ctx, interfaceID)
		if left == 0 || ctx.Err() != nil {
			return
		}
		wait := s.backoff[len(s.backoff)-1]
		if attempt < len(s.backoff) {
			wait = s.backoff[attempt]
		}
		log.Printf("pending CCU deletions: %d left, retry in %s", left, wait)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// processPending makes one pass and returns the number of addresses left.
// Each address is checked against the saved configuration under the lock
// right before the ReGa call; the call itself runs without the lock (ReGa
// calls back into this daemon while deleting).
//
//   - in the saved configuration: configured (again); the entry is dropped
//     under the same lock, the CCU object stays.
//   - only in the running catalog: deleted from the file, but this process
//     still serves it; the entry stays until the next start.
//   - in neither: ReGa deleteDevices.
func (s *deleteService) processPending(ctx context.Context, interfaceID string) int {
	pending, err := config.LoadPending(s.configPath)
	if err != nil {
		log.Printf("pending CCU deletions: %v", err)
		return 1
	}
	left := 0
	for _, a := range pending {
		if ctx.Err() != nil {
			return left + 1
		}
		state, err := s.classify(a)
		if err != nil {
			log.Printf("pending CCU deletion %s: %v", a, err)
			left++
			continue
		}
		switch state {
		case pendingConfigured:
			log.Printf("pending CCU deletion %s dropped: device is configured", a)
			continue
		case pendingRunning:
			// Not counted as left: no retry loop; the next start handles it.
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		_, err = s.rega.Call(cctx, "deleteDevices", ccurpc.String(interfaceID), ccurpc.Array(ccurpc.String(a)))
		cancel()
		if err != nil {
			log.Printf("CCU deletion of %s failed: %v", a, err)
			left++
			continue
		}
		log.Printf("device %s removed from the CCU", a)
		if err := s.dropPending(a); err != nil {
			log.Printf("pending CCU deletions: %v", err)
			left++
		}
	}
	return left
}

type pendingState int

const (
	pendingDelete     pendingState = iota // in neither: delete in ReGa
	pendingConfigured                     // saved configuration has it: entry dropped
	pendingRunning                        // only the running catalog: wait for restart
)

func (s *deleteService) classify(a string) (pendingState, error) {
	unlock, err := config.LockConfig(s.configPath)
	if err != nil {
		return pendingDelete, err
	}
	defer unlock()
	cfg, err := config.Load(s.configPath)
	if err != nil {
		return pendingDelete, err
	}
	if config.DeviceAddresses(cfg)[a] {
		return pendingConfigured, config.RemovePending(s.configPath, a)
	}
	if s.announced[a] {
		return pendingRunning, nil
	}
	return pendingDelete, nil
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
