package handler

// ==============================================================================
// FIX ACCEPTOR (Server Side) — Simulates an Exchange or Broker
// ==============================================================================
//
// In the FIX world, there are two roles:
//
//   ACCEPTOR (this file)           INITIATOR (initiator.go)
//   ┌─────────────────┐            ┌─────────────────┐
//   │   Exchange /     │            │   Trader /       │
//   │   Broker         │◄──TCP────►│   Client App     │
//   │                  │            │                  │
//   │  Waits for       │            │  Connects to     │
//   │  connections     │            │  acceptor        │
//   │                  │            │                  │
//   │  Processes       │            │  Sends orders    │
//   │  orders          │            │                  │
//   │                  │            │  Receives        │
//   │  Sends execution │            │  execution       │
//   │  reports         │            │  reports         │
//   └─────────────────┘            └─────────────────┘
//
// === WHAT THIS ACCEPTOR DOES ===
//
//   1. Listens for TCP connections on a configured port
//   2. Handles the FIX Logon handshake
//   3. Receives trading messages (NewOrderSingle, OrderCancelRequest)
//   4. Simulates exchange behavior:
//      - Accepts most orders and sends ExecutionReports
//      - Rejects orders with quantity > 10000
//      - Simulates partial fills for orders with quantity > 1000
//   5. Monitors heartbeats and disconnects dead connections

import (
	"bufio"
	"fmt"
	"learn-fix-protocol/pkg/fix"
	"math/rand"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Acceptor is the server-side FIX engine.
//
// It listens for incoming TCP connections from initiators (trading clients),
// manages FIX sessions, and processes trading messages.
type Acceptor struct {
	// ─── Configuration ───
	ListenAddr string // TCP address to listen on (e.g., ":9876")
	CompID     string // Our identifier (e.g., "EXCHANGE")
	HeartBtInt int    // Heartbeat interval in seconds

	// ─── State ───
	listener net.Listener            // TCP listener
	sessions map[string]*fix.Session // Active sessions (keyed by SenderCompID of counterparty)
	orders   map[string]*OrderState  // Active orders (keyed by ClOrdID)

	// ─── Thread Safety ───
	mu sync.Mutex

	// ─── Control ───
	done chan struct{} // Closed when acceptor should stop

	// ─── Callbacks ───
	// You can set these to customize behavior:
	OnLogon   func(session *fix.Session) // Called when a client logs on
	OnMessage func(msg *fix.Message)     // Called for every received message
}

// OrderState tracks the state of an order on the exchange side.
//
// When a client submits a NewOrderSingle, we create an OrderState to track it.
// This allows us to simulate realistic order lifecycle events (partial fills,
// cancellations, etc.)
type OrderState struct {
	OrderID    string  // Exchange-assigned order ID
	ClOrdID    string  // Client's order ID
	Symbol     string  // Ticker symbol
	Side       string  // Buy or Sell
	OrderQty   int     // Original order quantity
	CumQty     int     // Cumulative quantity filled so far
	LeavesQty  int     // Remaining quantity to fill
	AvgPx      float64 // Average fill price
	OrdStatus  string  // Current order status
	Price      float64 // Limit price (for limit orders)
}

// NewAcceptor creates a new FIX acceptor (server).
//
// Parameters:
//   - listenAddr: TCP address to listen on (e.g., ":9876" or "localhost:9876")
//   - compID: this server's CompID (e.g., "EXCHANGE", "BROKER")
//   - heartBtInt: heartbeat interval in seconds (typically 30)
func NewAcceptor(listenAddr, compID string, heartBtInt int) *Acceptor {
	return &Acceptor{
		ListenAddr: listenAddr,
		CompID:     compID,
		HeartBtInt: heartBtInt,
		sessions:   make(map[string]*fix.Session),
		orders:     make(map[string]*OrderState),
		done:       make(chan struct{}),
	}
}

// Start begins listening for incoming FIX connections.
//
// This is the main entry point. It:
//   1. Opens a TCP port
//   2. Accepts incoming connections in a loop
//   3. Spawns a goroutine for each connection
func (a *Acceptor) Start() error {
	var err error
	a.listener, err = net.Listen("tcp", a.ListenAddr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", a.ListenAddr, err)
	}

	fmt.Println("╔═══════════════════════════════════════════════════════════════╗")
	fmt.Printf("║  🏦 FIX Acceptor (Exchange) started on %s\n", a.ListenAddr)
	fmt.Printf("║  📋 CompID: %s\n", a.CompID)
	fmt.Printf("║  💓 Heartbeat interval: %d seconds\n", a.HeartBtInt)
	fmt.Println("║  ⏳ Waiting for connections...")
	fmt.Println("╚═══════════════════════════════════════════════════════════════╝")

	// Accept connections in a loop
	for {
		conn, err := a.listener.Accept()
		if err != nil {
			select {
			case <-a.done:
				return nil // Server was stopped intentionally
			default:
				fmt.Printf("❌ Accept error: %v\n", err)
				continue
			}
		}

		fmt.Printf("\n🔌 New TCP connection from %s\n", conn.RemoteAddr())

		// Handle each connection in its own goroutine
		go a.handleConnection(conn)
	}
}

// Stop gracefully shuts down the acceptor.
func (a *Acceptor) Stop() {
	close(a.done)
	if a.listener != nil {
		a.listener.Close()
	}
}

// ==============================================================================
// CONNECTION HANDLING — Processing messages from a single client
// ==============================================================================

// handleConnection manages a single TCP connection with a FIX initiator.
//
// Flow:
//   1. Wait for Logon message
//   2. Validate and respond with Logon
//   3. Enter main message loop (process business messages)
//   4. Handle Logout or disconnection
func (a *Acceptor) handleConnection(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)

	var session *fix.Session
	var clientCompID string

	fmt.Println("  ⏳ Waiting for Logon message...")

	// ─── Main message loop ───
	for {
		// Read raw FIX message bytes from TCP
		rawMsg, err := readFIXMessage(reader)
		if err != nil {
			if session != nil {
				fmt.Printf("  ❌ Connection lost with %s: %v\n", clientCompID, err)
				session.SetState(fix.StateDisconnected)
			}
			return
		}

		// Parse the raw bytes into a Message struct
		msg, err := fix.Parse(rawMsg)
		if err != nil {
			fmt.Printf("  ⚠️  Failed to parse message: %v\n", err)
			continue
		}

		// Update session timing
		if session != nil {
			session.UpdateLastReceivedTime()
		}

		// Log every received message with pretty formatting
		msgType := msg.GetMsgType()
		fmt.Printf("\n  📨 ← RECEIVED [%s] from %s:\n", getMsgTypeName(msgType),
			msg.GetField(fix.TagSenderCompID))
		fmt.Print(msg.PrettyPrint())

		// ─── Route message by type ───
		switch msgType {

		case fix.MsgTypeLogon:
			// === LOGON HANDLING ===
			// The client wants to establish a session.
			// We validate it and send a Logon response.
			clientCompID = msg.GetField(fix.TagSenderCompID)

			session = fix.NewSession(a.CompID, clientCompID, a.HeartBtInt)
			session.SetState(fix.StateActive)
			session.UpdateLastReceivedTime()

			// Store the session
			a.mu.Lock()
			a.sessions[clientCompID] = session
			a.mu.Unlock()

			// Validate incoming sequence number
			inSeqNum, _ := strconv.Atoi(msg.GetField(fix.TagMsgSeqNum))
			if err := session.ValidateInSeqNum(inSeqNum); err != nil {
				fmt.Printf("  ⚠️  Sequence issue: %v\n", err)
			}

			// Send Logon response
			logonResp := fix.NewLogon(a.CompID, clientCompID, session.NextOutSeqNum(), a.HeartBtInt)
			a.sendMessage(conn, session, logonResp)

			fmt.Printf("\n  ✅ Session ESTABLISHED with %s\n", clientCompID)
			fmt.Println("  ════════════════════════════════════════")

			// Start heartbeat monitor in background
			go a.heartbeatMonitor(conn, session)

			if a.OnLogon != nil {
				a.OnLogon(session)
			}

		case fix.MsgTypeHeartbeat:
			// === HEARTBEAT RECEIVED ===
			// The client is alive. Just update the last received time (already done above).
			testReqID := msg.GetField(fix.TagTestReqID)
			if testReqID != "" {
				fmt.Printf("  💓 Heartbeat (response to TestRequest %s)\n", testReqID)
			} else {
				fmt.Println("  💓 Heartbeat received")
			}

		case fix.MsgTypeTestRequest:
			// === TEST REQUEST RECEIVED ===
			// The client is checking if we're alive. Respond with a Heartbeat
			// containing the same TestReqID.
			testReqID := msg.GetField(fix.TagTestReqID)
			hb := fix.NewHeartbeat(a.CompID, clientCompID, session.NextOutSeqNum(), testReqID)
			a.sendMessage(conn, session, hb)

		case fix.MsgTypeNewOrderSingle:
			// === NEW ORDER RECEIVED ===
			// The client wants to buy/sell something. Process it!
			a.handleNewOrder(conn, session, msg)

		case fix.MsgTypeOrderCancelRequest:
			// === CANCEL REQUEST RECEIVED ===
			// The client wants to cancel an existing order.
			a.handleCancelRequest(conn, session, msg)

		case fix.MsgTypeLogout:
			// === LOGOUT RECEIVED ===
			// The client wants to end the session.
			fmt.Printf("\n  👋 %s requested Logout\n", clientCompID)

			// Send Logout response
			logoutResp := fix.NewLogout(a.CompID, clientCompID, session.NextOutSeqNum(), "Goodbye")
			a.sendMessage(conn, session, logoutResp)

			session.SetState(fix.StateDisconnected)
			fmt.Printf("  ✅ Session with %s ended gracefully\n", clientCompID)
			return

		default:
			fmt.Printf("  ❓ Unknown message type: %s\n", msgType)
		}

		if a.OnMessage != nil {
			a.OnMessage(msg)
		}
	}
}

// ==============================================================================
// ORDER HANDLING — Simulating exchange behavior
// ==============================================================================

// handleNewOrder processes a NewOrderSingle message from a client.
//
// Simulated exchange rules:
//   - Quantity > 10000 → REJECT (simulates risk limits)
//   - Quantity > 1000  → Accept, then fill in multiple chunks (partial fills)
//   - Quantity <= 1000 → Accept; immediately fill at a simulated price
func (a *Acceptor) handleNewOrder(conn net.Conn, session *fix.Session, msg *fix.Message) {
	clOrdID := msg.GetField(fix.TagClOrdID)
	symbol := msg.GetField(fix.TagSymbol)
	side := msg.GetField(fix.TagSide)
	qtyStr := msg.GetField(fix.TagOrderQty)
	ordType := msg.GetField(fix.TagOrdType)
	priceStr := msg.GetField(fix.TagPrice)

	qty, _ := strconv.Atoi(qtyStr)
	price, _ := strconv.ParseFloat(priceStr, 64)

	// Generate exchange-side order ID
	orderID := fmt.Sprintf("EX-%d", time.Now().UnixNano()%100000)

	fmt.Printf("\n  📝 Processing order: %s %d %s @ %s (ClOrdID=%s)\n",
		sideToString(side), qty, symbol, priceString(ordType, price), clOrdID)

	// ─── Rule 1: Reject large orders (risk management simulation) ───
	if qty > 10000 {
		fmt.Printf("  ❌ REJECTED: Quantity %d exceeds maximum limit of 10000\n", qty)

		// Send rejection ExecutionReport
		rejectReport := fix.NewExecutionReport(
			a.CompID, session.TargetCompID, session.NextOutSeqNum(),
			orderID,
			fmt.Sprintf("EXEC-%d", time.Now().UnixNano()%100000),
			clOrdID, symbol, side,
			fix.ExecTypeRejected, fix.OrdStatusRejected,
			0, 0, 0, qty, 0,
		)
		rejectReport.SetField(fix.TagText, "Order quantity exceeds maximum limit of 10000")
		a.sendMessage(conn, session, rejectReport)
		return
	}

	// ─── Rule 2: Accept the order (send "New" acknowledgment) ───
	order := &OrderState{
		OrderID:   orderID,
		ClOrdID:   clOrdID,
		Symbol:    symbol,
		Side:      side,
		OrderQty:  qty,
		CumQty:    0,
		LeavesQty: qty,
		AvgPx:     0,
		OrdStatus: fix.OrdStatusNew,
		Price:     price,
	}

	a.mu.Lock()
	a.orders[clOrdID] = order
	a.mu.Unlock()

	// Send "New" (acknowledged) ExecutionReport
	ackReport := fix.NewExecutionReport(
		a.CompID, session.TargetCompID, session.NextOutSeqNum(),
		orderID,
		fmt.Sprintf("EXEC-%d", time.Now().UnixNano()%100000),
		clOrdID, symbol, side,
		fix.ExecTypeNew, fix.OrdStatusNew,
		0, 0, 0, qty, 0,
	)
	a.sendMessage(conn, session, ackReport)
	fmt.Printf("  ✅ Order %s ACCEPTED (OrderID=%s)\n", clOrdID, orderID)

	// ─── Rule 3: Simulate fills ───
	if qty > 1000 {
		// Large order → simulate partial fills in chunks
		go a.simulatePartialFills(conn, session, order)
	} else {
		// Small order → fill immediately
		go a.simulateImmediateFill(conn, session, order)
	}
}

// simulateImmediateFill simulates an order being filled immediately at a random price.
func (a *Acceptor) simulateImmediateFill(conn net.Conn, session *fix.Session, order *OrderState) {
	// Small delay to simulate exchange processing time
	time.Sleep(500 * time.Millisecond)

	// Generate a fill price (random around the limit price, or around $100 for market orders)
	fillPrice := order.Price
	if fillPrice == 0 {
		fillPrice = 100.0 + rand.Float64()*10 // Random price between $100-$110 for market orders
	}
	fillPrice = fillPrice + (rand.Float64()-0.5)*2 // Add some random slippage

	// Update order state
	a.mu.Lock()
	order.CumQty = order.OrderQty
	order.LeavesQty = 0
	order.AvgPx = fillPrice
	order.OrdStatus = fix.OrdStatusFilled
	a.mu.Unlock()

	// Send "Filled" ExecutionReport
	fillReport := fix.NewExecutionReport(
		a.CompID, session.TargetCompID, session.NextOutSeqNum(),
		order.OrderID,
		fmt.Sprintf("EXEC-%d", time.Now().UnixNano()%100000),
		order.ClOrdID, order.Symbol, order.Side,
		fix.ExecTypeFill, fix.OrdStatusFilled,
		order.OrderQty, fillPrice,
		order.OrderQty, 0, fillPrice,
	)
	a.sendMessage(conn, session, fillReport)

	fmt.Printf("  🎯 Order %s FILLED: %d @ %.2f\n", order.ClOrdID, order.OrderQty, fillPrice)
}

// simulatePartialFills simulates an order being filled in multiple chunks over time.
//
// This is realistic behavior for large orders on real exchanges. A big order
// might be matched against multiple smaller orders on the order book, resulting
// in several partial fills before the order is complete.
//
// Example: Order for 5000 shares might fill as:
//   Fill 1: 2000 shares @ $150.10
//   Fill 2: 2000 shares @ $150.15
//   Fill 3: 1000 shares @ $150.20
func (a *Acceptor) simulatePartialFills(conn net.Conn, session *fix.Session, order *OrderState) {
	remaining := order.OrderQty
	basePrice := order.Price
	if basePrice == 0 {
		basePrice = 100.0 + rand.Float64()*10
	}

	fillNum := 0
	totalCost := 0.0

	for remaining > 0 {
		// Wait between fills (simulates time between matches on the order book)
		time.Sleep(time.Duration(1+rand.Intn(2)) * time.Second)

		// Determine fill quantity (random chunk between 20-50% of remaining)
		fillQty := remaining
		if remaining > 500 {
			fillQty = remaining/3 + rand.Intn(remaining/3)
		}
		if fillQty > remaining {
			fillQty = remaining
		}

		fillNum++

		// Each fill gets a slightly different price (market impact simulation)
		fillPrice := basePrice + float64(fillNum)*0.05 + (rand.Float64()-0.5)*0.5

		// Update order state
		a.mu.Lock()
		order.CumQty += fillQty
		order.LeavesQty = order.OrderQty - order.CumQty
		totalCost += float64(fillQty) * fillPrice
		order.AvgPx = totalCost / float64(order.CumQty)
		remaining -= fillQty

		if remaining <= 0 {
			order.OrdStatus = fix.OrdStatusFilled
		} else {
			order.OrdStatus = fix.OrdStatusPartiallyFilled
		}
		a.mu.Unlock()

		// Determine exec type and ord status
		execType := fix.ExecTypePartialFill
		ordStatus := fix.OrdStatusPartiallyFilled
		if remaining <= 0 {
			execType = fix.ExecTypeFill
			ordStatus = fix.OrdStatusFilled
		}

		// Send ExecutionReport for this fill
		fillReport := fix.NewExecutionReport(
			a.CompID, session.TargetCompID, session.NextOutSeqNum(),
			order.OrderID,
			fmt.Sprintf("EXEC-%d", time.Now().UnixNano()%100000),
			order.ClOrdID, order.Symbol, order.Side,
			execType, ordStatus,
			fillQty, fillPrice,
			order.CumQty, order.LeavesQty, order.AvgPx,
		)
		a.sendMessage(conn, session, fillReport)

		fmt.Printf("  🎯 Partial fill #%d: %d @ %.2f (cumQty=%d, leavesQty=%d)\n",
			fillNum, fillQty, fillPrice, order.CumQty, order.LeavesQty)
	}

	fmt.Printf("  ✅ Order %s FULLY FILLED: %d shares, avgPx=%.2f\n",
		order.ClOrdID, order.OrderQty, order.AvgPx)
}

// handleCancelRequest processes an OrderCancelRequest from a client.
func (a *Acceptor) handleCancelRequest(conn net.Conn, session *fix.Session, msg *fix.Message) {
	origClOrdID := msg.GetField(fix.TagOrigClOrdID)
	clOrdID := msg.GetField(fix.TagClOrdID)

	a.mu.Lock()
	order, exists := a.orders[origClOrdID]
	a.mu.Unlock()

	if !exists {
		// Order not found — send cancel reject
		fmt.Printf("  ❌ Cannot cancel: order %s not found\n", origClOrdID)
		a.sendCancelReject(conn, session, clOrdID, origClOrdID, "Unknown order", "1")
		return
	}

	if order.OrdStatus == fix.OrdStatusFilled {
		// Order already fully filled — too late to cancel
		fmt.Printf("  ❌ Cannot cancel: order %s already filled\n", origClOrdID)
		a.sendCancelReject(conn, session, clOrdID, origClOrdID, "Too late to cancel - order already filled", "0")
		return
	}

	// Cancel the order
	a.mu.Lock()
	order.OrdStatus = fix.OrdStatusCanceled
	order.LeavesQty = 0
	a.mu.Unlock()

	// Send canceled ExecutionReport
	cancelReport := fix.NewExecutionReport(
		a.CompID, session.TargetCompID, session.NextOutSeqNum(),
		order.OrderID,
		fmt.Sprintf("EXEC-%d", time.Now().UnixNano()%100000),
		origClOrdID, order.Symbol, order.Side,
		fix.ExecTypeCanceled, fix.OrdStatusCanceled,
		0, 0, order.CumQty, 0, order.AvgPx,
	)
	a.sendMessage(conn, session, cancelReport)

	fmt.Printf("  ✅ Order %s CANCELED (filled %d of %d before cancel)\n",
		origClOrdID, order.CumQty, order.OrderQty)
}

// sendCancelReject sends an OrderCancelReject message.
func (a *Acceptor) sendCancelReject(conn net.Conn, session *fix.Session,
	clOrdID, origClOrdID, reason, cxlRejReason string) {
	msg := fix.NewMessage()
	fix.SetCommonHeaders(msg, fix.MsgTypeOrderCancelReject, a.CompID, session.TargetCompID, session.NextOutSeqNum())
	msg.SetField(fix.TagClOrdID, clOrdID)
	msg.SetField(fix.TagOrigClOrdID, origClOrdID)
	msg.SetField(fix.TagOrdStatus, fix.OrdStatusRejected)
	msg.SetField(fix.TagCxlRejResponseTo, "1")
	msg.SetField(fix.TagCxlRejReason, cxlRejReason)
	msg.SetField(fix.TagText, reason)
	a.sendMessage(conn, session, msg)
}

// ==============================================================================
// HEARTBEAT MONITORING
// ==============================================================================

// heartbeatMonitor runs in a background goroutine and:
//   1. Sends heartbeats when we've been idle too long
//   2. Sends TestRequests when we haven't heard from the client
//   3. Disconnects if the client appears dead
func (a *Acceptor) heartbeatMonitor(conn net.Conn, session *fix.Session) {
	ticker := time.NewTicker(time.Duration(session.HeartBtInt/2) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			if !session.IsActive() {
				return // Session ended
			}

			// Check if we need to send a heartbeat
			if session.NeedsHeartbeat() {
				hb := fix.NewHeartbeat(a.CompID, session.TargetCompID, session.NextOutSeqNum(), "")
				a.sendMessage(conn, session, hb)
			}

			// Check if we should disconnect due to communication failure
			if session.ShouldDisconnect() {
				fmt.Printf("  ⚠️  No response from %s — disconnecting\n", session.TargetCompID)
				session.SetState(fix.StateDisconnected)
				conn.Close()
				return
			}

		case <-a.done:
			return
		}
	}
}

// ==============================================================================
// MESSAGE SENDING
// ==============================================================================

// sendMessage serializes and sends a FIX message over the TCP connection.
func (a *Acceptor) sendMessage(conn net.Conn, session *fix.Session, msg *fix.Message) {
	raw := msg.Build()
	_, err := conn.Write(raw)
	if err != nil {
		fmt.Printf("  ❌ Failed to send message: %v\n", err)
		return
	}

	session.UpdateLastSentTime()

	fmt.Printf("\n  📤 → SENT [%s] to %s:\n", getMsgTypeName(msg.GetMsgType()),
		msg.GetField(fix.TagTargetCompID))
	fmt.Print(msg.PrettyPrint())
}

// ==============================================================================
// TCP MESSAGE READING
// ==============================================================================

// readFIXMessage reads a complete FIX message from a TCP stream.
//
// FIX messages don't have a simple length-prefix or newline delimiter.
// Instead, we look for the pattern "10=XXX\x01" (checksum) which ALWAYS
// terminates a FIX message.
//
// This is a simplified reader. A production FIX engine would use the
// BodyLength (tag 9) for more efficient reading.
func readFIXMessage(reader *bufio.Reader) ([]byte, error) {
	var buf []byte

	for {
		b, err := reader.ReadByte()
		if err != nil {
			return nil, err
		}
		buf = append(buf, b)

		// Check if we've reached the end of a FIX message.
		// A FIX message always ends with "10=XXX\x01" where XXX is the 3-digit checksum.
		// We look for the SOH after the checksum field.
		if b == 0x01 && len(buf) >= 7 { // Minimum: "10=000\x01" = 7 bytes
			// Check if the last field was the checksum (tag 10)
			tail := string(buf[len(buf)-7:])
			if strings.HasPrefix(tail, "10=") {
				return buf, nil
			}
			// Also check for 8-byte pattern "10=XXX\x01" at the end
			if len(buf) >= 8 {
				tail2 := string(buf[len(buf)-8:])
				if strings.Contains(tail2, "10=") {
					return buf, nil
				}
			}
		}
	}
}

// ==============================================================================
// HELPER FUNCTIONS
// ==============================================================================

func getMsgTypeName(msgType string) string {
	names := map[string]string{
		fix.MsgTypeLogon:              "Logon",
		fix.MsgTypeLogout:             "Logout",
		fix.MsgTypeHeartbeat:          "Heartbeat",
		fix.MsgTypeTestRequest:        "TestRequest",
		fix.MsgTypeResendRequest:      "ResendRequest",
		fix.MsgTypeReject:             "Reject",
		fix.MsgTypeNewOrderSingle:     "NewOrderSingle",
		fix.MsgTypeExecutionReport:    "ExecutionReport",
		fix.MsgTypeOrderCancelRequest: "OrderCancelRequest",
		fix.MsgTypeOrderCancelReject:  "OrderCancelReject",
	}
	if name, ok := names[msgType]; ok {
		return name
	}
	return msgType
}

func sideToString(side string) string {
	if side == fix.SideBuy {
		return "BUY"
	}
	return "SELL"
}

func priceString(ordType string, price float64) string {
	if ordType == fix.OrdTypeMarket {
		return "MARKET"
	}
	return fmt.Sprintf("%.2f", price)
}
