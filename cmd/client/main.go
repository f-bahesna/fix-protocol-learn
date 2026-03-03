package main

// ==============================================================================
// FIX CLIENT (Interactive Trading Terminal)
// ==============================================================================
//
// This program starts a FIX initiator that connects to the exchange server
// and provides an interactive menu to send different types of orders.
//
// === HOW TO RUN ===
//   1. First, start the server:  go run ./cmd/server/
//   2. Then, start this client:  go run ./cmd/client/
//
// === INTERACTIVE MENU ===
//   You'll get a menu like:
//     1. Buy AAPL (100 shares, Market)
//     2. Buy GOOGL (50 shares, Limit $2800)
//     3. Sell AAPL (200 shares, Market)
//     4. Buy BBRI (5000 shares - triggers PARTIAL FILLS)
//     5. Buy TSLA (99999 shares - triggers REJECTION)
//     6. Cancel last order
//     7. Quit
//
// === WHAT YOU'LL SEE ===
//   - The full FIX logon handshake
//   - Orders being sent with all their FIX fields
//   - Execution reports coming back from the "exchange"
//   - Partial fills arriving over time for large orders
//   - Order rejections with error messages

import (
	"bufio"
	"fmt"
	"learn-fix-protocol/pkg/fix"
	"learn-fix-protocol/pkg/handler"
	"os"
	"strings"
	"time"
)

func main() {
	// ─── Configuration ───
	serverAddr := "localhost:9876" // Address of our FIX server
	compID     := "TRADER_APP"     // Our FIX CompID
	targetID   := "EXCHANGE"       // The server's FIX CompID
	heartBtInt := 30               // Heartbeat interval

	// Create the FIX initiator (trading client)
	client := handler.NewInitiator(serverAddr, compID, targetID, heartBtInt)

	// ─── Connect and perform Logon ───
	if err := client.Connect(); err != nil {
		fmt.Printf("❌ Failed to connect: %v\n", err)
		fmt.Println("\n💡 Make sure the server is running first:")
		fmt.Println("   go run ./cmd/server/")
		os.Exit(1)
	}

	// Give the session a moment to stabilize
	time.Sleep(500 * time.Millisecond)

	// ─── Interactive trading menu ───
	reader := bufio.NewReader(os.Stdin)
	orderNum := 0
	lastOrderID := ""

	for {
		fmt.Println("\n╔═══════════════════════════════════════════════════════════════╗")
		fmt.Println("║                    📈 TRADING MENU                            ║")
		fmt.Println("╠═══════════════════════════════════════════════════════════════╣")
		fmt.Println("║  1. Buy  AAPL   100 shares  @ Market                        ║")
		fmt.Println("║  2. Buy  GOOGL   50 shares  @ Limit $2800.00                ║")
		fmt.Println("║  3. Sell AAPL   200 shares  @ Market                        ║")
		fmt.Println("║  4. Buy  BBRI  5000 shares  @ Limit $4500 (PARTIAL FILLS!)  ║")
		fmt.Println("║  5. Buy  TSLA 99999 shares  @ Market      (WILL BE REJECTED)║")
		fmt.Println("║  6. Cancel last order                                        ║")
		fmt.Println("║  7. Quit                                                     ║")
		fmt.Println("╚═══════════════════════════════════════════════════════════════╝")
		fmt.Print("\n  → Choose an option (1-7): ")

		input, _ := reader.ReadString('\n')
		input = strings.TrimSpace(input)

		switch input {
		case "1":
			// ─── Scenario: Simple market buy order ───
			// This is the most basic order type. "Buy 100 shares of AAPL at
			// whatever the current market price is."
			orderNum++
			clOrdID := fmt.Sprintf("ORD-%03d", orderNum)
			lastOrderID = clOrdID
			client.SendNewOrder(clOrdID, "AAPL", fix.SideBuy, 100, fix.OrdTypeMarket, 0)

		case "2":
			// ─── Scenario: Limit buy order ───
			// "Buy 50 shares of GOOGL, but ONLY if the price is $2800 or less."
			// A limit order lets you specify the maximum price you're willing to pay.
			orderNum++
			clOrdID := fmt.Sprintf("ORD-%03d", orderNum)
			lastOrderID = clOrdID
			client.SendNewOrder(clOrdID, "GOOGL", fix.SideBuy, 50, fix.OrdTypeLimit, 2800.00)

		case "3":
			// ─── Scenario: Market sell order ───
			// "Sell 200 shares of AAPL at the current market price."
			orderNum++
			clOrdID := fmt.Sprintf("ORD-%03d", orderNum)
			lastOrderID = clOrdID
			client.SendNewOrder(clOrdID, "AAPL", fix.SideSell, 200, fix.OrdTypeMarket, 0)

		case "4":
			// ─── Scenario: Large order → PARTIAL FILLS ───
			// When you submit a large order (>1000 shares), the exchange usually
			// can't fill it all at once. It matches your order against multiple
			// smaller orders on the order book, resulting in several partial fills.
			// Watch the execution reports arrive one by one!
			orderNum++
			clOrdID := fmt.Sprintf("ORD-%03d", orderNum)
			lastOrderID = clOrdID
			client.SendNewOrder(clOrdID, "BBRI", fix.SideBuy, 5000, fix.OrdTypeLimit, 4500.00)
			fmt.Println("\n  ⏳ Watch for partial fill execution reports arriving...")

		case "5":
			// ─── Scenario: Order REJECTION ───
			// Orders with quantity > 10000 are rejected by our simulated exchange.
			// In real life, rejections happen for many reasons:
			//   - Insufficient buying power
			//   - Invalid symbol
			//   - Market closed
			//   - Risk limits exceeded
			orderNum++
			clOrdID := fmt.Sprintf("ORD-%03d", orderNum)
			client.SendNewOrder(clOrdID, "TSLA", fix.SideBuy, 99999, fix.OrdTypeMarket, 0)
			fmt.Println("\n  ⏳ This order should be REJECTED...")

		case "6":
			// ─── Scenario: Cancel an order ───
			// You can cancel an order before it's fully filled.
			// But if it's already filled, the cancel will be REJECTED!
			if lastOrderID == "" {
				fmt.Println("  ⚠️  No orders to cancel yet. Send an order first!")
				continue
			}
			orderNum++
			cancelID := fmt.Sprintf("CXL-%03d", orderNum)
			client.SendCancelOrder(cancelID, lastOrderID, "AAPL", fix.SideBuy, 100)
			fmt.Println("\n  ⏳ Waiting for cancel response...")

		case "7":
			// ─── Graceful shutdown ───
			fmt.Println("\n  👋 Disconnecting from exchange...")
			client.Disconnect()
			fmt.Println("  ✅ Goodbye!")
			os.Exit(0)

		default:
			fmt.Println("  ❓ Invalid choice. Please enter 1-7.")
		}

		// Wait for responses to arrive
		time.Sleep(2 * time.Second)
	}
}
