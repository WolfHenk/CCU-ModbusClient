// -----------------------------------------------------------------------------
// Projekt:      CCU-ModbusClient
// Datei:        cmd/ccu-modbusclientd/xmlrpc.go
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
	"context"
	"github.com/WolfHenk/CCU-ModbusClient/internal/ccurpc"
	"github.com/WolfHenk/CCU-ModbusClient/internal/config"
	"github.com/WolfHenk/CCU-ModbusClient/internal/engine"
	"log"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

func serveXMLRPC(ctx context.Context, path, addr, restartCmd string) error {
	cfg, err := loadClientConfig(path, false)
	if err != nil {
		return err
	}
	catalog, err := ccurpc.CatalogFromClientConfig(cfg)
	if err != nil {
		return err
	}
	eng := engine.New()
	eng.Start(ctx, cfg)
	defer eng.Stop()
	go func() {
		if err := ccurpc.PollClientSnapshots(ctx, catalog, cfg, eng, snapshotInterval(cfg)); err != nil {
			log.Printf("client snapshot: %v", err)
		}
	}()
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	defer listener.Close()
	handler := ccurpc.NewHandler()
	if err := ccurpc.RegisterCCUReadMethods(handler, catalog); err != nil {
		return err
	}
	if err := ccurpc.RegisterXMLRPCWrites(handler, cfg, eng); err != nil {
		return err
	}
	queue, err := ccurpc.NewEventQueue(1024)
	if err != nil {
		return err
	}
	// Further XML-RPC clients (CCU-Historian): copies of the ReGa events.
	subscribers := ccurpc.NewSubscribers(ctx, catalog, queue)
	go func() {
		if err := ccurpc.PumpClientEvents(ctx, catalog, subscribers, pumpInterval(cfg)); err != nil {
			log.Printf("event pump: %v", err)
		}
	}()
	var deliveryCancel context.CancelFunc
	var deliveryMu sync.Mutex
	defer func() {
		deliveryMu.Lock()
		if deliveryCancel != nil {
			deliveryCancel()
		}
		deliveryMu.Unlock()
	}()
	deletions := &deleteService{configPath: path, restartCmd: restartCmd, restartIn: time.Second, rega: ccurpc.Client{URL: "http://127.0.0.1:1999/"}}
	if err := deletions.register(handler); err != nil {
		return err
	}
	configured := config.DeviceAddresses(cfg)
	registration := ccurpc.NewInterfaceRegistration()
	registration.OnInit = func(receiver, id string) error {
		if _, err := strconv.ParseUint(id, 10, 32); err != nil {
			// not ReGa (numeric interface ID): independent subscriber;
			// never touches the ReGa announcement or delivery below
			if err := subscribers.Subscribe(receiver, id); err != nil {
				return err
			}
			log.Printf("subscriber registered: %s (%s)", receiver, id)
			return nil
		}
		if err := ccurpc.AnnounceDevices(ctx, ccurpc.Client{URL: "http://127.0.0.1:1999/"}, id, catalog); err != nil {
			return err
		}
		// Explicitly deleted devices: remove their CCU objects (after init
		// has returned; ReGa calls back into this daemon while deleting).
		go deletions.processPending(ctx, id, configured)
		deliveryMu.Lock()
		if deliveryCancel != nil {
			deliveryCancel()
		}
		deliveryCtx, cancel := context.WithCancel(ctx)
		deliveryCancel = cancel
		deliveryMu.Unlock()
		go func() {
			if err := ccurpc.DeliverEventsForInterface(deliveryCtx, queue, ccurpc.Client{URL: "http://127.0.0.1:1999/"}, id); err != nil {
				log.Printf("event delivery: %v", err)
			}
		}()
		return nil
	}
	registration.OnDeinit = func(receiver string) {
		subscribers.Unsubscribe(receiver)
	}
	if err := registration.Register(handler); err != nil {
		return err
	}
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			if ctx.Err() != nil {
				return
			}
			const receiver = "xmlrpc_bin://127.0.0.1:31999"
			if _, ok := registration.Receiver(receiver); ok {
				return
			}
			id, err := ccurpc.ResolveClientInterfaceID(ctx, "http://127.0.0.1:8181/rega.exe")
			if err == nil {
				err = registration.Bootstrap(receiver, id)
				if err == nil {
					log.Printf("ReGa auto-registration successful: interface %s", id)
					return
				}
			}
			if err != nil {
				log.Printf("ReGa auto-registration retry: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()

	mux := http.NewServeMux()
	mux.Handle("/RPC3", handler)
	server := &http.Server{Handler: mux}
	go func() { <-ctx.Done(); _ = server.Close() }()
	err = server.Serve(listener)
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}
