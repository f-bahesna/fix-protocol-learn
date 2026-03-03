package main

// ==============================================================================
// SCENARIO: Order Rejected (Quantity Exceeds Limit)
// ==============================================================================
//
// === THE ISSUE ===
// A trader sends a buy order for 99,999 shares, but the exchange has a risk
// limit that rejects orders with quantity > 10,000.
//
// === WHAT HAPPENS ===
// 1. Client connects and logs on to the exchange
// 2. Client sends NewOrderSingle for 99,999 shares of TSLA
// 3. Exchange validates the order → quantity exceeds maximum limit
// 4. Exchange sends ExecutionReport with:
//    - ExecType=8 (Rejected)
//    - OrdStatus=8 (Rejected)
//    - Text="Order quantity exceeds maximum limit of 10000"
//
// === WHAT YOU LEARN ===
// - In real trading, orders can be rejected for many reasons:
//   • Risk limits (position size, order value, concentration limits)
//   • Invalid symbol (ticker doesn't exist)
//   • Market closed (trying to trade outside market hours)
//   • Insufficient funds / buying power
//   • Regulatory restrictions
// - The Execution Report (MsgType=8) is used for BOTH fills AND rejections
// - The Text field (Tag 58) provides a human-readable reason
//
// === HOW TO RUN ===
//   Terminal 1: go run ./cmd/server/
//   Terminal 2: go run ./examples/scenario_rejected_order.go

import (
	"fmt"
	"learn-fix-protocol/pkg/fix"
	"learn-fix-protocol/pkg/handler"
	"time"
)

func main() {
	fmt.Println("╔═══════════════════════════════════════════════════════════════╗")
	fmt.Println("║  📋 SCENARIO: Order Rejected (Quantity Exceeds Limit)        ║")
	fmt.Println("║                                                               ║")
	fmt.Println("║  A trader tries to buy 99,999 shares — the exchange rejects   ║")
	fmt.Println("║  it because the quantity exceeds the maximum limit of 10,000. ║")
	fmt.Println("╚═══════════════════════════════════════════════════════════════╝")

	// ─── Step 1: Connect to the exchange ───
	client := handler.NewInitiator("localhost:9876", "TRADER_REJECT", "EXCHANGE", 30)

	// Track if we received the rejection
	rejected := make(chan bool, 1)
	client.OnExecutionReport = func(msg *fix.Message) {
		if msg.GetField(fix.TagExecType) == fix.ExecTypeRejected {
			fmt.Println("\n  ════════════════════════════════════════")
			fmt.Println("  🔴 ORDER WAS REJECTED!")
			fmt.Printf("  Reason: %s\n", msg.GetField(fix.TagText))
			fmt.Println("  ════════════════════════════════════════")
			rejected <- true
		}
	}

	if err := client.Connect(); err != nil {
		fmt.Printf("❌ Failed to connect: %v\n", err)
		fmt.Println("💡 Make sure the server is running: go run ./cmd/server/")
		return
	}

	time.Sleep(500 * time.Millisecond)

	// ─── Step 2: Send an order that will be REJECTED ───
	fmt.Println("\n  📤 Sending order: BUY 99,999 TSLA @ Market")
	fmt.Println("  (This WILL be rejected because qty > 10,000)")
	client.SendNewOrder("REJECT-001", "TSLA", fix.SideBuy, 99999, fix.OrdTypeMarket, 0)

	// ─── Step 3: Wait for the rejection ───
	select {
	case <-rejected:
		fmt.Println("\n  ✅ Scenario complete! The order was correctly rejected.")
	case <-time.After(5 * time.Second):
		fmt.Println("\n  ⚠️  Timeout waiting for rejection.")
	}

	// ─── Cleanup ───
	time.Sleep(1 * time.Second)
	client.Disconnect()
}
