package main

// ==============================================================================
// SCENARIO: Sequence Number Gap Detection
// ==============================================================================
//
// === THE ISSUE ===
// Messages can be lost during transmission. When the receiving side detects a gap
// in sequence numbers (e.g., receives #5 after #3, missing #4), it knows
// messages were lost and initiates gap recovery.
//
// === WHAT HAPPENS ===
// 1. Client connects and logs on normally
// 2. Client sends an order with correct sequence number
// 3. Client MANUALLY sends another message with a SKIPPED sequence number
//    (simulating a gap caused by network issues)
// 4. Server detects the gap and logs a warning
//
// === WHAT YOU LEARN ===
// - Sequence numbers are the heart of FIX reliability
// - Each side tracks outgoing (sent) and incoming (expected) seq numbers
// - When a gap is detected, the receiver can send a ResendRequest (MsgType=2)
//   to request retransmission of the missing messages
// - Sequence numbers NEVER reset during a session (unless both sides agree)
// - On reconnection, seq numbers can optionally be reset (with ResetSeqNumFlag)
//
// === SEQUENCE NUMBER FLOW (Normal) ===
//
//   Client SeqNum    Direction    Server SeqNum
//       1           ────►Logon────►     1
//       1           ◄────Logon────◄     1
//       2           ────►Order────►     2
//       2           ◄────ExecR────◄     2
//       3           ────►Order────►     3
//
// === SEQUENCE NUMBER FLOW (With Gap) ===
//
//   Client SeqNum    Direction    Server SeqNum
//       1           ────►Logon────►     1
//       1           ◄────Logon────◄     1
//       2           ────►Order────►     2
//       5           ────►Order────►   Expected 3, got 5! GAP!
//       ??          ◄────ResendReq◄     (Request messages 3-4)
//
// === HOW TO RUN ===
//   Terminal 1: go run ./cmd/server/
//   Terminal 2: go run ./examples/scenario_sequence_gap.go

import (
	"fmt"
	"learn-fix-protocol/pkg/fix"
	"learn-fix-protocol/pkg/handler"
	"strconv"
	"time"
)

func main() {
	fmt.Println("╔═══════════════════════════════════════════════════════════════╗")
	fmt.Println("║  📋 SCENARIO: Sequence Number Gap Detection                  ║")
	fmt.Println("║                                                               ║")
	fmt.Println("║  Simulates a network issue where messages are lost, causing   ║")
	fmt.Println("║  a gap in sequence numbers. The server detects the gap.       ║")
	fmt.Println("╚═══════════════════════════════════════════════════════════════╝")

	// ─── Step 1: Connect normally ───
	client := handler.NewInitiator("localhost:9876", "TRADER_GAP", "EXCHANGE", 30)

	if err := client.Connect(); err != nil {
		fmt.Printf("❌ Failed to connect: %v\n", err)
		fmt.Println("💡 Make sure the server is running: go run ./cmd/server/")
		return
	}

	time.Sleep(500 * time.Millisecond)

	// ─── Step 2: Send a normal order (correct sequence) ───
	fmt.Println("\n  📤 Sending normal order (correct sequence number)...")
	client.SendNewOrder("GAP-001", "AAPL", fix.SideBuy, 100, fix.OrdTypeMarket, 0)
	time.Sleep(2 * time.Second)

	// ─── Step 3: Manually advance sequence number to create a GAP ───
	fmt.Println("\n  ⚠️  SIMULATING SEQUENCE GAP!")
	fmt.Println("  Skipping sequence numbers 3, 4...") 
	fmt.Println("  The next message will have seq num much higher than expected.")

	// Manually advance the session's outgoing sequence number
	session := client.GetSession()
	// Skip several sequence numbers to simulate lost messages
	session.NextOutSeqNum() // Consume #3
	session.NextOutSeqNum() // Consume #4 
	session.NextOutSeqNum() // Consume #5

	// Now send with sequence number 6 (server expects 3)
	nextSeq := session.NextOutSeqNum() // This will be 7
	fmt.Printf("\n  📤 Sending order with seq num %d (server expects 3) — GAP!\n", nextSeq)
	
	// Build the message manually with the high sequence number
	msg := fix.NewNewOrderSingle("TRADER_GAP", "EXCHANGE", nextSeq,
		"GAP-002", "GOOGL", fix.SideBuy, 50, fix.OrdTypeLimit, 2800.00)
	_ = msg
	
	// Use the client's regular send which already got the right seq
	client.SendNewOrder("GAP-002", "GOOGL", fix.SideBuy, 50, fix.OrdTypeLimit, 2800.00)

	fmt.Println("\n  ⏳ Check the SERVER terminal — it should log a sequence gap warning!")
	fmt.Println("  The server detected that messages were missing between seq 3 and the received seq.")

	// ─── Step 4: Show what the seq numbers look like ───
	fmt.Println("\n  ════════════════════════════════════════")
	fmt.Println("  📊 SEQUENCE NUMBER SUMMARY:")
	fmt.Printf("  Client next outgoing seq: %d\n", session.NextOutSeqNum())
	fmt.Printf("  Client expected incoming seq: %d\n", session.GetExpectedInSeqNum())
	fmt.Println()
	fmt.Println("  💡 KEY TAKEAWAY:")
	fmt.Println("  In production FIX engines, a sequence gap triggers a")
	fmt.Println("  ResendRequest (MsgType=2) to recover the lost messages.")
	fmt.Println("  This is how FIX guarantees NO messages are ever permanently lost.")
	fmt.Println("  ════════════════════════════════════════")

	_ = strconv.Itoa(0) // just to keep strconv imported

	time.Sleep(2 * time.Second)
	client.Disconnect()
}
