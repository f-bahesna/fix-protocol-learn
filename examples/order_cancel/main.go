package main

// ==============================================================================
// SCENARIO: Cancel an Already-Filled Order
// ==============================================================================
//
// === THE ISSUE ===
// A trader submits a small order, which gets filled immediately. Then they
// try to cancel it — but it's too late! The exchange rejects the cancel request.
//
// === WHAT HAPPENS ===
// 1. Client sends a buy order for 100 shares of AAPL
// 2. Exchange fills it immediately (sends ExecutionReport with Fill)
// 3. Client THEN tries to cancel the order
// 4. Exchange rejects the cancel: "Too late — order already filled!"
//
// === ORDER LIFECYCLE ===
//
//   ┌──────────┐     ┌──────────┐     ┌──────────┐     ┌──────────┐
//   │ PENDING  │────►│   NEW    │────►│  FILLED  │     │ CANCELED │
//   │ (sent)   │     │ (ack'd)  │     │ (done!)  │     │          │
//   └──────────┘     └─────┬────┘     └──────────┘     └──────────┘
//                          │                                 ▲
//                          │     When order is NEW,           │
//                          │     cancel CAN succeed ──────────┘
//                          │
//                          │     When order is FILLED,
//                          └──── cancel WILL BE REJECTED!
//
// === WHAT YOU LEARN ===
// - Orders can only be canceled while they're "active" (New or PartiallyFilled)
// - Once an order is Filled, it cannot be canceled or modified
// - The exchange responds with OrderCancelReject (MsgType=9) when cancel fails
// - CxlRejReason (Tag 102) tells you WHY: "0" = Too late, "1" = Unknown order
// - In real trading, this race condition happens constantly with fast markets!
//
// === HOW TO RUN ===
//   Terminal 1: go run ./cmd/server/
//   Terminal 2: go run ./examples/scenario_order_cancel.go

import (
	"fmt"
	"learn-fix-protocol/pkg/fix"
	"learn-fix-protocol/pkg/handler"
	"time"
)

func main() {
	fmt.Println("╔═══════════════════════════════════════════════════════════════╗")
	fmt.Println("║  📋 SCENARIO: Cancel an Already-Filled Order                 ║")
	fmt.Println("║                                                               ║")
	fmt.Println("║  Order fills immediately → Then cancel attempted → REJECTED!  ║")
	fmt.Println("╚═══════════════════════════════════════════════════════════════╝")

	client := handler.NewInitiator("localhost:9876", "TRADER_CANCEL", "EXCHANGE", 30)

	// Track events
	filled := make(chan bool, 1)
	cancelRejected := make(chan bool, 1)

	client.OnExecutionReport = func(msg *fix.Message) {
		if msg.GetField(fix.TagExecType) == fix.ExecTypeFill {
			fmt.Println("\n  🎯 Order FILLED! Now let's try to cancel it...")
			filled <- true
		}
	}

	client.OnReject = func(msg *fix.Message) {
		fmt.Println("\n  ════════════════════════════════════════")
		fmt.Println("  🔴 CANCEL REJECTED!")
		fmt.Printf("  Reason: %s\n", msg.GetField(fix.TagText))
		fmt.Println("  ════════════════════════════════════════")
		cancelRejected <- true
	}

	if err := client.Connect(); err != nil {
		fmt.Printf("❌ Failed to connect: %v\n", err)
		fmt.Println("💡 Make sure the server is running: go run ./cmd/server/")
		return
	}

	time.Sleep(500 * time.Millisecond)

	// ─── Step 1: Send a small order (will be filled immediately) ───
	fmt.Println("\n  📤 Step 1: Sending BUY 100 AAPL @ Market")
	fmt.Println("  (Small order — will be filled immediately)")
	client.SendNewOrder("CANCEL-001", "AAPL", fix.SideBuy, 100, fix.OrdTypeMarket, 0)

	// Wait for the fill
	select {
	case <-filled:
		// Order was filled!
	case <-time.After(5 * time.Second):
		fmt.Println("  ⚠️  Timeout waiting for fill")
	}

	// ─── Step 2: Try to cancel the filled order ───
	time.Sleep(1 * time.Second)
	fmt.Println("\n  📤 Step 2: Attempting to CANCEL the filled order...")
	fmt.Println("  (This will FAIL because the order is already filled)")
	client.SendCancelOrder("CXL-CANCEL-001", "CANCEL-001", "AAPL", fix.SideBuy, 100)

	// Wait for the cancel rejection
	select {
	case <-cancelRejected:
		fmt.Println("\n  ✅ Scenario complete! Cancel was correctly rejected.")
	case <-time.After(5 * time.Second):
		fmt.Println("  ⚠️  Timeout waiting for cancel rejection")
	}

	fmt.Println("\n  💡 KEY TAKEAWAY:")
	fmt.Println("  In real markets, the race between fills and cancels is")
	fmt.Println("  extremely common. High-frequency traders deal with this")
	fmt.Println("  thousands of times per second. Always handle cancel rejections!")

	time.Sleep(1 * time.Second)
	client.Disconnect()
}
