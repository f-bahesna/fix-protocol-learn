package handler

// ==============================================================================
// FIX INITIATOR (Client Side) — Simulates a Trading Client
// ==============================================================================
//
// The Initiator is the CLIENT in a FIX session. In real trading:
//   - A hedge fund's trading system is an initiator
//   - A broker's order routing system is an initiator
//   - An algorithmic trading bot is an initiator
//
// The initiator CONNECTS TO an acceptor (exchange/broker) and sends orders.
//
// === CONNECTION FLOW ===
//
//   Initiator (You)                    Acceptor (Exchange)
//     │                                     │
//     │──── TCP Connect ───────────────────►│
//     │                                     │
//     │──── Logon (A) ─────────────────────►│  "Hello, I'm TRADER_APP"
//     │                                     │
//     │◄──── Logon (A) ────────────────────│  "Hello TRADER_APP, welcome!"
//     │                                     │
//     │     ═══ SESSION IS NOW ACTIVE ═══   │
//     │                                     │
//     │──── NewOrderSingle (D) ────────────►│  "Buy 100 AAPL at $150"
//     │                                     │
//     │◄──── ExecutionReport (8) ──────────│  "Order accepted"
//     │                                     │
//     │◄──── ExecutionReport (8) ──────────│  "100 shares filled at $150.05"
//     │                                     │
//     │──── Logout (5) ────────────────────►│  "Goodbye"
//     │                                     │
//     │◄──── Logout (5) ──────────────────│  "Goodbye"
//     │                                     │
//     │     ═══ SESSION ENDED ═══           │

import (
	"bufio"
	"fmt"
	"learn-fix-protocol/pkg/fix"
	"net"
	"strconv"
	"time"
)

// Initiator is the client-side FIX engine.
//
// It connects to a FIX acceptor (exchange/broker), establishes a session,
// and provides methods to send trading messages.
type Initiator struct {
	// ─── Configuration ───
	ServerAddr string // Address to connect to (e.g., "localhost:9876")
	CompID     string // Our identifier (e.g., "TRADER_APP")
	TargetID   string // The server's identifier (e.g., "EXCHANGE")
	HeartBtInt int    // Heartbeat interval in seconds

	// ─── Connection State ───
	conn    net.Conn     // TCP connection to the acceptor
	session *fix.Session // FIX session state
	reader  *bufio.Reader

	// ─── Control ───
	done chan struct{}

	// ─── Callbacks ───
	// Set these to handle incoming messages from the exchange:
	OnExecutionReport func(msg *fix.Message) // Called when we receive an execution report
	OnReject          func(msg *fix.Message)  // Called when our message is rejected
}

// NewInitiator creates a new FIX initiator (client).
//
// Parameters:
//   - serverAddr: the acceptor's address (e.g., "localhost:9876")
//   - compID: your identifier (e.g., "TRADER_APP")
//   - targetID: the acceptor's identifier (e.g., "EXCHANGE")
//   - heartBtInt: heartbeat interval in seconds (typically 30)
func NewInitiator(serverAddr, compID, targetID string, heartBtInt int) *Initiator {
	return &Initiator{
		ServerAddr: serverAddr,
		CompID:     compID,
		TargetID:   targetID,
		HeartBtInt: heartBtInt,
		done:       make(chan struct{}),
	}
}

// ==============================================================================
// CONNECTION LIFECYCLE
// ==============================================================================

// Connect establishes a TCP connection and performs the FIX Logon handshake.
//
// This is the FIRST thing you call. It:
//   1. Dials a TCP connection to the acceptor
//   2. Creates a FIX session
//   3. Sends a Logon message
//   4. Waits for the Logon response
//   5. Starts background goroutines for heartbeats and message reading
//
// Returns an error if connection or logon fails.
func (i *Initiator) Connect() error {
	fmt.Println("\n╔═══════════════════════════════════════════════════════════════╗")
	fmt.Printf("║  📱 FIX Initiator (Trading Client)\n")
	fmt.Printf("║  📋 CompID: %s → Connecting to %s\n", i.CompID, i.TargetID)
	fmt.Printf("║  🌐 Server: %s\n", i.ServerAddr)
	fmt.Println("╚═══════════════════════════════════════════════════════════════╝")

	// ─── Step 1: TCP Connection ───
	fmt.Println("\n  🔌 Establishing TCP connection...")
	var err error
	i.conn, err = net.DialTimeout("tcp", i.ServerAddr, 10*time.Second)
	if err != nil {
		return fmt.Errorf("failed to connect to %s: %w", i.ServerAddr, err)
	}
	fmt.Printf("  ✅ TCP connected to %s\n", i.ServerAddr)

	i.reader = bufio.NewReader(i.conn)

	// ─── Step 2: Create Session ───
	i.session = fix.NewSession(i.CompID, i.TargetID, i.HeartBtInt)

	// ─── Step 3: Send Logon ───
	fmt.Println("\n  📤 Sending Logon message...")
	logon := fix.NewLogon(i.CompID, i.TargetID, i.session.NextOutSeqNum(), i.HeartBtInt)
	if err := i.sendMessage(logon); err != nil {
		return fmt.Errorf("failed to send Logon: %w", err)
	}
	i.session.SetState(fix.StateLogonSent)

	// ─── Step 4: Wait for Logon Response ───
	fmt.Println("  ⏳ Waiting for Logon response from exchange...")
	rawResp, err := readFIXMessage(i.reader)
	if err != nil {
		return fmt.Errorf("failed to read Logon response: %w", err)
	}

	resp, err := fix.Parse(rawResp)
	if err != nil {
		return fmt.Errorf("failed to parse Logon response: %w", err)
	}

	if resp.GetMsgType() != fix.MsgTypeLogon {
		return fmt.Errorf("expected Logon response, got %s", resp.GetMsgType())
	}

	i.session.SetState(fix.StateActive)
	i.session.UpdateLastReceivedTime()

	fmt.Println("\n  ✅ FIX Session ESTABLISHED!")
	fmt.Println("  ════════════════════════════════════════")
	fmt.Printf("  📤 Logon response:\n%s", resp.PrettyPrint())

	// ─── Step 5: Start background routines ───
	go i.readLoop()        // Read incoming messages
	go i.heartbeatLoop()   // Send heartbeats

	return nil
}

// Disconnect gracefully terminates the FIX session.
func (i *Initiator) Disconnect() error {
	if i.session == nil || !i.session.IsActive() {
		return nil
	}

	fmt.Println("\n  👋 Sending Logout...")
	logout := fix.NewLogout(i.CompID, i.TargetID, i.session.NextOutSeqNum(), "Client shutdown")
	if err := i.sendMessage(logout); err != nil {
		return err
	}
	i.session.SetState(fix.StateLogoutSent)

	// Wait briefly for Logout response
	time.Sleep(1 * time.Second)

	close(i.done)
	i.session.SetState(fix.StateDisconnected)
	return i.conn.Close()
}

// ==============================================================================
// SENDING ORDERS — The fun part!
// ==============================================================================

// SendNewOrder sends a NewOrderSingle message to the exchange.
//
// This is what a trader does when they want to buy or sell something.
//
// Parameters:
//   - clOrdID: your unique order identifier (e.g., "ORD-001")
//   - symbol: what to trade (e.g., "AAPL", "GOOGL", "BBRI")
//   - side: SideBuy ("1") or SideSell ("2")
//   - qty: how many shares
//   - ordType: OrdTypeMarket ("1") or OrdTypeLimit ("2")
//   - price: limit price (ignored for market orders)
//
// Returns an error if the message couldn't be sent.
func (i *Initiator) SendNewOrder(clOrdID, symbol, side string, qty int, ordType string, price float64) error {
	if !i.session.IsActive() {
		return fmt.Errorf("session is not active (state: %s)", i.session.GetState())
	}

	msg := fix.NewNewOrderSingle(
		i.CompID, i.TargetID, i.session.NextOutSeqNum(),
		clOrdID, symbol, side, qty, ordType, price,
	)

	fmt.Printf("\n  📝 Sending order: %s %d %s @ %s\n",
		sideToString(side), qty, symbol, priceString(ordType, price))

	return i.sendMessage(msg)
}

// SendCancelOrder sends an OrderCancelRequest to cancel an existing order.
//
// Parameters:
//   - clOrdID: new unique ID for this cancel request
//   - origClOrdID: the ClOrdID of the order to cancel
//   - symbol: ticker symbol of the original order
//   - side: side of the original order
//   - qty: quantity of the original order
func (i *Initiator) SendCancelOrder(clOrdID, origClOrdID, symbol, side string, qty int) error {
	if !i.session.IsActive() {
		return fmt.Errorf("session is not active")
	}

	msg := fix.NewOrderCancelRequest(
		i.CompID, i.TargetID, i.session.NextOutSeqNum(),
		clOrdID, origClOrdID, symbol, side, qty,
	)

	fmt.Printf("\n  🚫 Sending cancel for order %s\n", origClOrdID)

	return i.sendMessage(msg)
}

// SendTestRequest sends a TestRequest to check if the exchange is alive.
func (i *Initiator) SendTestRequest(testReqID string) error {
	if !i.session.IsActive() {
		return fmt.Errorf("session is not active")
	}

	msg := fix.NewTestRequest(i.CompID, i.TargetID, i.session.NextOutSeqNum(), testReqID)
	fmt.Printf("\n  🔍 Sending TestRequest (ID=%s)\n", testReqID)
	return i.sendMessage(msg)
}

// ==============================================================================
// BACKGROUND LOOPS
// ==============================================================================

// readLoop continuously reads and processes incoming messages from the exchange.
//
// This runs in a background goroutine and handles:
//   - Heartbeats (connection monitoring)
//   - ExecutionReports (order updates)
//   - TestRequests (liveness checks)
//   - Logout (session termination)
func (i *Initiator) readLoop() {
	for {
		select {
		case <-i.done:
			return
		default:
		}

		rawMsg, err := readFIXMessage(i.reader)
		if err != nil {
			select {
			case <-i.done:
				return
			default:
				fmt.Printf("\n  ❌ Read error: %v\n", err)
				i.session.SetState(fix.StateDisconnected)
				return
			}
		}

		msg, err := fix.Parse(rawMsg)
		if err != nil {
			fmt.Printf("  ⚠️  Parse error: %v\n", err)
			continue
		}

		i.session.UpdateLastReceivedTime()

		// Validate sequence number
		inSeqNum, _ := strconv.Atoi(msg.GetField(fix.TagMsgSeqNum))
		if err := i.session.ValidateInSeqNum(inSeqNum); err != nil {
			fmt.Printf("  ⚠️  Sequence issue: %v\n", err)
		}

		msgType := msg.GetMsgType()

		switch msgType {
		case fix.MsgTypeHeartbeat:
			fmt.Println("  💓 Heartbeat from exchange")

		case fix.MsgTypeTestRequest:
			// Exchange is checking if we're alive — respond with Heartbeat
			testReqID := msg.GetField(fix.TagTestReqID)
			hb := fix.NewHeartbeat(i.CompID, i.TargetID, i.session.NextOutSeqNum(), testReqID)
			i.sendMessage(hb)

		case fix.MsgTypeExecutionReport:
			// The exchange is telling us about our order!
			fmt.Printf("\n  📨 ← EXECUTION REPORT:\n%s", msg.PrettyPrint())

			execType := msg.GetField(fix.TagExecType)
			switch execType {
			case fix.ExecTypeNew:
				fmt.Println("  ✅ Order ACCEPTED by exchange")
			case fix.ExecTypePartialFill:
				fmt.Printf("  📊 PARTIAL FILL: %s shares @ $%s (total filled: %s, remaining: %s)\n",
					msg.GetField(fix.TagLastQty), msg.GetField(fix.TagLastPx),
					msg.GetField(fix.TagCumQty), msg.GetField(fix.TagLeavesQty))
			case fix.ExecTypeFill:
				fmt.Printf("  🎯 FULLY FILLED: %s shares @ $%s\n",
					msg.GetField(fix.TagLastQty), msg.GetField(fix.TagLastPx))
			case fix.ExecTypeRejected:
				fmt.Printf("  ❌ ORDER REJECTED: %s\n", msg.GetField(fix.TagText))
			case fix.ExecTypeCanceled:
				fmt.Println("  🚫 ORDER CANCELED")
			}

			if i.OnExecutionReport != nil {
				i.OnExecutionReport(msg)
			}

		case fix.MsgTypeOrderCancelReject:
			fmt.Printf("\n  ❌ CANCEL REJECTED:\n%s", msg.PrettyPrint())
			fmt.Printf("  Reason: %s\n", msg.GetField(fix.TagText))

			if i.OnReject != nil {
				i.OnReject(msg)
			}

		case fix.MsgTypeLogout:
			fmt.Println("\n  👋 Exchange sent Logout")
			i.session.SetState(fix.StateDisconnected)
			return

		default:
			fmt.Printf("\n  📨 ← Received [%s]:\n%s", getMsgTypeName(msgType), msg.PrettyPrint())
		}
	}
}

// heartbeatLoop sends periodic heartbeats to keep the connection alive.
func (i *Initiator) heartbeatLoop() {
	ticker := time.NewTicker(time.Duration(i.HeartBtInt) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ticker.C:
			if !i.session.IsActive() {
				return
			}

			if i.session.NeedsHeartbeat() {
				hb := fix.NewHeartbeat(i.CompID, i.TargetID, i.session.NextOutSeqNum(), "")
				i.sendMessage(hb)
			}

		case <-i.done:
			return
		}
	}
}

// ==============================================================================
// MESSAGE SENDING
// ==============================================================================

// sendMessage serializes and sends a FIX message over the TCP connection.
func (i *Initiator) sendMessage(msg *fix.Message) error {
	raw := msg.Build()
	_, err := i.conn.Write(raw)
	if err != nil {
		return fmt.Errorf("failed to send: %w", err)
	}

	i.session.UpdateLastSentTime()

	fmt.Printf("\n  📤 → SENT [%s]:\n%s", getMsgTypeName(msg.GetMsgType()), msg.PrettyPrint())
	return nil
}

// GetSession returns the current session (for advanced usage).
func (i *Initiator) GetSession() *fix.Session {
	return i.session
}
