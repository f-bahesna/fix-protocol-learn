package main

// ==============================================================================
// FIX SERVER (Exchange Simulator)
// ==============================================================================
//
// This program starts a FIX acceptor that simulates a stock exchange.
// It listens for incoming connections from trading clients and processes orders.
//
// === HOW TO RUN ===
//   go run ./cmd/server/
//
// Then start the client in another terminal:
//   go run ./cmd/client/
//
// === WHAT IT SIMULATES ===
//   - Accepts logon from trading clients
//   - Processes buy/sell orders:
//     • Orders with qty <= 1000 → immediately filled
//     • Orders with qty > 1000  → filled in multiple chunks (partial fills)
//     • Orders with qty > 10000 → REJECTED (risk limit exceeded)
//   - Handles order cancellation requests
//   - Monitors heartbeats and disconnects idle clients

import (
	"fmt"
	"learn-fix-protocol/pkg/handler"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	// ─── Configuration ───
	listenAddr := ":9876"     // TCP port to listen on
	compID := "EXCHANGE"      // This server's FIX CompID
	heartBtInt := 30          // Heartbeat interval in seconds

	// Create the FIX acceptor (exchange server)
	acceptor := handler.NewAcceptor(listenAddr, compID, heartBtInt)

	// ─── Start the server in a goroutine ───
	go func() {
		if err := acceptor.Start(); err != nil {
			fmt.Printf("Acceptor error: %v\n", err)
			os.Exit(1)
		}
	}()

	// ─── Wait for Ctrl+C to stop ───
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	fmt.Println("\n\n  🛑 Shutting down FIX server...")
	acceptor.Stop()
	fmt.Println("  ✅ Server stopped.")
}
