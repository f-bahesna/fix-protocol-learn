package main

// ==============================================================================
// SCENARIO: Partial Fill Execution
// ==============================================================================
//
// === THE ISSUE ===
// When you submit a large order, the exchange usually can't fill it all at once.
// Your order gets matched against multiple smaller orders sitting on the
// "order book" — resulting in several partial fills before completion.
//
// === WHAT HAPPENS ===
// 1. Client sends a buy order for 5,000 shares of BBRI at limit $4,500
// 2. Exchange acknowledges the order (New)
// 3. Exchange starts filling in chunks:
//    - Fill 1: ~1,800 shares @ $4,500.05
//    - Fill 2: ~1,600 shares @ $4,500.10
//    - Fill 3: ~1,600 shares @ $4,500.15 (final fill)
// 4. Each fill generates a separate ExecutionReport
//
// === ORDER BOOK VISUALIZATION ===
//
// Imagine the exchange's order book for BBRI looks like this:
//
//   ┌──────────────────────────────────────────┐
//   │           ORDER BOOK (BBRI)              │
//   ├──────────────────────────────────────────┤
//   │  SELL ORDERS (people wanting to sell)    │
//   │  1,800 shares @ $4,500.05  ◄── Match 1  │
//   │  1,600 shares @ $4,500.10  ◄── Match 2  │
//   │  1,600 shares @ $4,500.15  ◄── Match 3  │
//   │  3,000 shares @ $4,500.20               │
//   ├──────────────────────────────────────────┤
//   │  YOUR BUY ORDER:                         │
//   │  5,000 shares @ $4,500 (limit)           │
//   │                                          │
//   │  Your order matches against the sell     │
//   │  orders above, filling in 3 chunks.      │
//   └──────────────────────────────────────────┘
//
// === EXECUTION REPORT FIELDS FOR PARTIAL FILLS ===
//
//   Report │ ExecType │ LastQty │ CumQty │ LeavesQty │   AvgPx
//   ───────┼──────────┼─────────┼────────┼───────────┼──────────
//   #1     │ New      │    0    │    0   │   5000    │    0.00
//   #2     │ Partial  │ 1800   │ 1800   │   3200    │ 4500.05
//   #3     │ Partial  │ 1600   │ 3400   │   1600    │ 4500.07
//   #4     │ Fill     │ 1600   │ 5000   │      0    │ 4500.10
//
//   CumQty    = Total filled so far
//   LeavesQty = Remaining quantity (goes to 0 when fully filled)
//   AvgPx     = Weighted average price of all fills
//
// === WHAT YOU LEARN ===
// - Large orders are rarely filled in a single execution
// - CumQty tracks cumulative filled quantity across all partial fills
// - LeavesQty tracks how many shares are still waiting
// - AvgPx is the volume-weighted average price of all fills
// - ExecType=1 (PartialFill) vs ExecType=2 (Fill) tells you if the order is done
//
// === HOW TO RUN ===
//   Terminal 1: go run ./cmd/server/
//   Terminal 2: go run ./examples/scenario_partial_fill.go

import (
	"fmt"
	"learn-fix-protocol/pkg/fix"
	"learn-fix-protocol/pkg/handler"
	"time"
)

func main() {
	fmt.Println("╔═══════════════════════════════════════════════════════════════╗")
	fmt.Println("║  📋 SCENARIO: Partial Fill Execution                         ║")
	fmt.Println("║                                                               ║")
	fmt.Println("║  A large order (5000 shares) is filled in multiple chunks,    ║")
	fmt.Println("║  each generating a separate ExecutionReport.                  ║")
	fmt.Println("╚═══════════════════════════════════════════════════════════════╝")

	client := handler.NewInitiator("localhost:9876", "TRADER_PARTIAL", "EXCHANGE", 30)

	// Track fills
	fillCount := 0
	fullyFilled := make(chan bool, 1)

	client.OnExecutionReport = func(msg *fix.Message) {
		execType := msg.GetField(fix.TagExecType)

		switch execType {
		case fix.ExecTypeNew:
			fmt.Println("\n  ✅ Order acknowledged (New)")
			fmt.Println("  ⏳ Waiting for fills to arrive...")

		case fix.ExecTypePartialFill:
			fillCount++
			fmt.Printf("\n  📊 PARTIAL FILL #%d:\n", fillCount)
			fmt.Printf("     Last fill: %s shares @ $%s\n",
				msg.GetField(fix.TagLastQty), msg.GetField(fix.TagLastPx))
			fmt.Printf("     Total filled so far: %s shares\n",
				msg.GetField(fix.TagCumQty))
			fmt.Printf("     Remaining: %s shares\n",
				msg.GetField(fix.TagLeavesQty))
			fmt.Printf("     Avg price: $%s\n",
				msg.GetField(fix.TagAvgPx))

		case fix.ExecTypeFill:
			fillCount++
			fmt.Printf("\n  🎯 FINAL FILL #%d (Order Complete!):\n", fillCount)
			fmt.Printf("     Last fill: %s shares @ $%s\n",
				msg.GetField(fix.TagLastQty), msg.GetField(fix.TagLastPx))
			fmt.Printf("     Total filled: %s shares\n",
				msg.GetField(fix.TagCumQty))
			fmt.Printf("     Remaining: %s shares (should be 0)\n",
				msg.GetField(fix.TagLeavesQty))
			fmt.Printf("     Average price: $%s\n",
				msg.GetField(fix.TagAvgPx))
			fullyFilled <- true
		}
	}

	if err := client.Connect(); err != nil {
		fmt.Printf("❌ Failed to connect: %v\n", err)
		fmt.Println("💡 Make sure the server is running: go run ./cmd/server/")
		return
	}

	time.Sleep(500 * time.Millisecond)

	// ─── Send a large order that will be partially filled ───
	fmt.Println("\n  📤 Sending: BUY 5000 BBRI @ Limit $4500.00")
	fmt.Println("  (Large order — will be filled in multiple chunks)")
	fmt.Println("  ⏳ Watch the partial fills arrive one by one...")
	client.SendNewOrder("PARTIAL-001", "BBRI", fix.SideBuy, 5000, fix.OrdTypeLimit, 4500.00)

	// Wait for all fills
	select {
	case <-fullyFilled:
		fmt.Println("\n  ════════════════════════════════════════")
		fmt.Printf("  ✅ Order FULLY FILLED in %d executions!\n", fillCount)
		fmt.Println()
		fmt.Println("  💡 KEY TAKEAWAY:")
		fmt.Println("  In real markets, partial fills are the norm for large orders.")
		fmt.Println("  Your trading system must handle multiple ExecutionReports")
		fmt.Println("  per order and track CumQty/LeavesQty to know the true state.")
		fmt.Println("  ════════════════════════════════════════")
	case <-time.After(30 * time.Second):
		fmt.Println("  ⚠️  Timeout waiting for fills")
	}

	time.Sleep(1 * time.Second)
	client.Disconnect()
}
