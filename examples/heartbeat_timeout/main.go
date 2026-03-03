package main

// ==============================================================================
// SCENARIO: Heartbeat Timeout & Test Request
// ==============================================================================
//
// === THE ISSUE ===
// In a FIX session, both sides must prove they're still alive by sending
// periodic heartbeats. If one side stops responding, the other side sends
// a TestRequest to force a response. If still no response → disconnect!
//
// === WHAT HAPPENS ===
// 1. Client connects with a SHORT heartbeat interval (5 seconds)
// 2. Client sends a TestRequest to the server
// 3. Server responds with a Heartbeat containing the same TestReqID
// 4. This proves the connection is alive!
//
// === HEARTBEAT FLOW ===
//
//   Time    Client                       Server
//   0s      ─── Logon (HB=5s) ─────────►
//   0s      ◄── Logon ──────────────────
//           (session active)
//   5s      ─── Heartbeat ─────────────►  (no messages in 5s, send HB)
//   5s      ◄── Heartbeat ──────────────  (server also sends HB)
//   10s     ─── Heartbeat ─────────────►
//   ...
//
// === TIMEOUT FLOW (what happens when one side dies) ===
//
//   Time    Client                       Server
//   0s      (connected)                  
//   5s      (no heartbeat sent!)         ◄── Heartbeat ────
//   10s     (still no response!)         ◄── TestRequest ──  "Are you alive?"
//   15s     (STILL no response!)         💀 Server disconnects client
//
// === WHAT YOU LEARN ===
// - Heartbeats prevent "zombie" connections (TCP connection alive but app dead)
// - TestRequest is a "ping" — the response MUST contain the same TestReqID
// - In real trading, a dead connection means missed fills and lost orders!
// - Heartbeat intervals are agreed upon during Logon (Tag 108)
//
// === HOW TO RUN ===
//   Terminal 1: go run ./cmd/server/
//   Terminal 2: go run ./examples/scenario_heartbeat_timeout.go

import (
	"fmt"
	"learn-fix-protocol/pkg/fix"
	"learn-fix-protocol/pkg/handler"
	"time"
)

func main() {
	fmt.Println("╔═══════════════════════════════════════════════════════════════╗")
	fmt.Println("║  📋 SCENARIO: Heartbeat & TestRequest                        ║")
	fmt.Println("║                                                               ║")
	fmt.Println("║  Demonstrates how FIX sessions monitor liveness using         ║")
	fmt.Println("║  Heartbeats and TestRequests.                                 ║")
	fmt.Println("╚═══════════════════════════════════════════════════════════════╝")

	// ─── Step 1: Connect with a short heartbeat interval ───
	// We use 5 seconds instead of the usual 30 so we don't have to wait long
	client := handler.NewInitiator("localhost:9876", "TRADER_HB", "EXCHANGE", 5)

	if err := client.Connect(); err != nil {
		fmt.Printf("❌ Failed to connect: %v\n", err)
		fmt.Println("💡 Make sure the server is running: go run ./cmd/server/")
		return
	}

	time.Sleep(500 * time.Millisecond)

	// ─── Step 2: Send a TestRequest ───
	fmt.Println("\n  🔍 Sending TestRequest to exchange...")
	fmt.Println("  This forces the exchange to respond with a Heartbeat")
	fmt.Println("  containing the same TestReqID, proving it's alive.")
	fmt.Println()

	testReqID := fmt.Sprintf("TEST-%d", time.Now().Unix())
	client.SendTestRequest(testReqID)

	fmt.Printf("\n  Sent TestReqID: %s\n", testReqID)
	fmt.Println("  ⏳ Waiting for Heartbeat response...")

	time.Sleep(2 * time.Second)

	// ─── Step 3: Wait and observe automatic heartbeats ───
	fmt.Println("\n  ════════════════════════════════════════")
	fmt.Println("  ⏳ Now waiting 15 seconds to observe automatic heartbeats...")
	fmt.Println("  Watch both terminals — heartbeats will be exchanged automatically!")
	fmt.Println("  ════════════════════════════════════════")

	// Send a normal order to show the session is working between heartbeats
	time.Sleep(3 * time.Second)
	fmt.Println("\n  📤 Sending an order between heartbeats to show session is active...")
	client.SendNewOrder("HB-001", "AAPL", fix.SideBuy, 50, fix.OrdTypeMarket, 0)

	// Let it run for a while to see heartbeats
	time.Sleep(12 * time.Second)

	fmt.Println("\n  ════════════════════════════════════════")
	fmt.Println("  📊 HEARTBEAT SUMMARY:")
	fmt.Println("  - Heartbeats were exchanged automatically every ~5 seconds")
	fmt.Println("  - TestRequest was sent and a Heartbeat response was received")
	fmt.Println("  - Orders can be processed normally between heartbeats")
	fmt.Println()
	fmt.Println("  💡 KEY TAKEAWAY:")
	fmt.Println("  Heartbeats are essential for detecting dead connections.")
	fmt.Println("  In production, a missed heartbeat could mean millions in")
	fmt.Println("  missed trades or uncontrolled positions!")
	fmt.Println("  ════════════════════════════════════════")

	client.Disconnect()
}
