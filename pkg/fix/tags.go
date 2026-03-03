// Package fix provides a from-scratch implementation of the FIX (Financial Information eXchange)
// protocol for educational purposes. This package helps you understand how electronic trading
// systems communicate using the FIX standard.
//
// === WHAT IS FIX? ===
// FIX is *the* standard protocol used by stock exchanges, brokers, and institutional traders
// worldwide to send orders, receive trade confirmations, and exchange market data in real-time.
// Think of it as HTTP for the trading world — but much older (since 1992) and purpose-built
// for speed and reliability in financial markets.
//
// === HOW FIX MESSAGES WORK ===
// Every FIX message is a sequence of "tag=value" pairs separated by a special delimiter
// character called SOH (Start Of Header, ASCII code 1). For example:
//
//   8=FIX.4.2|9=65|35=A|49=CLIENT|56=SERVER|34=1|52=20240101-00:00:00|98=0|108=30|10=123|
//   (where | represents the SOH character)
//
// Each "tag" is a number that identifies what kind of data follows. This file defines all
// the common tag numbers as Go constants so we can write readable code instead of magic numbers.
package fix

// ==============================================================================
// FIX TAG CONSTANTS
// ==============================================================================
// Tags are integer identifiers for each field in a FIX message.
// The FIX protocol defines hundreds of tags, but these are the most important ones
// you'll encounter in everyday trading.
//
// Tags are organized into 3 groups:
//   1. Header tags   — present in EVERY message (like HTTP headers)
//   2. Business tags  — carry the actual trading data
//   3. Trailer tags   — always at the end for integrity checking

// ─────────────────────────────────────────────────
// HEADER TAGS — These appear at the start of every FIX message
// ─────────────────────────────────────────────────

const (
	// TagBeginString (8) — ALWAYS the first field in any FIX message.
	// It identifies which version of FIX is being used.
	// Example: 8=FIX.4.2 means "this message uses FIX version 4.2"
	// Common values: "FIX.4.0", "FIX.4.1", "FIX.4.2", "FIX.4.4", "FIXT.1.1"
	TagBeginString = 8

	// TagBodyLength (9) — ALWAYS the second field. It tells the receiver
	// how many bytes are in the message body (everything between tag 9 and tag 10).
	// This is crucial for TCP streaming where messages arrive as continuous bytes
	// and the receiver needs to know where one message ends and the next begins.
	TagBodyLength = 9

	// TagMsgType (35) — The MOST IMPORTANT tag! It tells you what kind of
	// message this is (logon? new order? trade confirmation?).
	// The receiver uses this to decide how to process the message.
	// See the MsgType constants below for all possible values.
	TagMsgType = 35

	// TagSenderCompID (49) — Identifies WHO is sending this message.
	// "CompID" = Company Identifier. In production, this might be "GOLDMANSACHS" or "NYSE".
	// Both sides agree on these IDs before they start communicating.
	TagSenderCompID = 49

	// TagTargetCompID (56) — Identifies WHO should receive this message.
	// Together with SenderCompID, this uniquely identifies a communication channel.
	// Example: SenderCompID=BROKER_A, TargetCompID=EXCHANGE_X
	TagTargetCompID = 56

	// TagMsgSeqNum (34) — A sequential counter (1, 2, 3, ...) for each message sent.
	// Both sides track this independently. If a message is lost or arrives out of order,
	// the gap in sequence numbers triggers a resend mechanism.
	// This is HOW FIX guarantees reliable message delivery over unreliable networks.
	TagMsgSeqNum = 34

	// TagSendingTime (52) — UTC timestamp of when the message was sent.
	// Format: YYYYMMDD-HH:MM:SS.sss (e.g., "20240301-14:30:00.123")
	// Used for auditing, latency measurement, and regulatory compliance.
	TagSendingTime = 52
)

// ─────────────────────────────────────────────────
// BUSINESS TAGS — These carry the actual trading information
// ─────────────────────────────────────────────────

const (
	// TagClOrdID (11) — Client Order ID. A unique identifier the CLIENT assigns
	// to each order. The exchange uses this to refer back to which order it's talking about.
	// Example: "ORD-2024-001", "abc123"
	// Think of it as YOUR reference number when you place an order.
	TagClOrdID = 11

	// TagOrigClOrdID (41) — Original Client Order ID. Used when you want to
	// CANCEL or MODIFY an existing order. You put the original order's ClOrdID here
	// so the exchange knows which order you're referring to.
	TagOrigClOrdID = 41

	// TagOrderID (37) — Order ID assigned by the EXCHANGE/BROKER (the other side).
	// Once your order is accepted, the exchange gives it this ID.
	// It's THEIR reference number for your order.
	TagOrderID = 37

	// TagExecID (17) — Execution ID. A unique identifier for each execution report.
	// One order can have MULTIPLE execution reports (e.g., partial fills),
	// so each report gets its own ExecID.
	TagExecID = 17

	// TagSymbol (55) — The ticker symbol of the financial instrument.
	// Examples: "AAPL" (Apple), "GOOGL" (Google), "BBRI" (Bank BRI), "TLKM" (Telkom)
	TagSymbol = 55

	// TagSide (54) — Are you BUYING or SELLING?
	// "1" = Buy (you want to purchase shares)
	// "2" = Sell (you want to sell shares you own)
	// "5" = Sell Short (sell shares you DON'T own, betting the price will drop)
	TagSide = 54

	// TagOrderQty (38) — How many shares/units do you want to buy or sell?
	// Example: 38=100 means "I want to trade 100 shares"
	TagOrderQty = 38

	// TagOrdType (40) — What TYPE of order is this?
	// "1" = Market order (buy/sell immediately at the best available price)
	// "2" = Limit order (buy/sell only at a specific price or better)
	// "3" = Stop order (triggers a market order when price reaches a level)
	TagOrdType = 40

	// TagPrice (44) — The price for limit orders.
	// Example: 44=150.50 means "I want to buy/sell at $150.50 per share"
	// Only required for limit orders (OrdType=2), not for market orders.
	TagPrice = 44

	// TagOrdStatus (39) — Current status of the order. Updated by the exchange.
	// "0" = New (order accepted, waiting to be filled)
	// "1" = Partially Filled (some shares traded, but not all)
	// "2" = Filled (all shares traded — order is done!)
	// "4" = Canceled (order was canceled before being fully filled)
	// "8" = Rejected (exchange refused the order — maybe bad symbol, bad qty, etc.)
	TagOrdStatus = 39

	// TagExecType (150) — What HAPPENED in this execution report?
	// "0" = New (order was accepted)
	// "1" = Partial Fill
	// "2" = Fill (completely filled)
	// "4" = Canceled
	// "8" = Rejected
	// Similar to OrdStatus but describes the EVENT, not the current state.
	TagExecType = 150

	// TagLeavesQty (151) — How many shares are STILL waiting to be filled?
	// Example: You ordered 100 shares, 60 were filled → LeavesQty=40
	TagLeavesQty = 151

	// TagCumQty (14) — How many shares have been filled SO FAR (cumulative)?
	// Example: You ordered 100 shares, 60 were filled → CumQty=60
	TagCumQty = 14

	// TagAvgPx (6) — Average price of all fills so far.
	// Example: 30 shares filled at $100, then 30 more at $102 → AvgPx=101.00
	TagAvgPx = 6

	// TagLastQty (32) — How many shares were filled in THIS particular fill?
	// Example: An order gets 3 partial fills of 30, 30, 40 → each report shows LastQty for that fill.
	TagLastQty = 32

	// TagLastPx (31) — The price at which the shares in THIS fill were executed.
	TagLastPx = 31

	// TagText (58) — Free-text field for human-readable messages.
	// Often used to explain WHY an order was rejected.
	// Example: 58=Insufficient buying power
	TagText = 58

	// TagTransactTime (60) — The time when a transaction actually occurred.
	// Different from SendingTime (52) which is when the MESSAGE was sent.
	TagTransactTime = 60

	// TagHandlInst (21) — Handling Instructions. Tells the broker HOW to handle the order.
	// "1" = Automated, private, no broker intervention
	// "2" = Automated, public, broker can intervene
	// "3" = Manual
	TagHandlInst = 21

	// TagCxlRejResponseTo (434) — In a cancel reject, tells you what was rejected.
	// "1" = Order Cancel Request was rejected
	// "2" = Order Cancel/Replace Request was rejected
	TagCxlRejResponseTo = 434

	// TagCxlRejReason (102) — Why the cancel was rejected.
	// "0" = Too late to cancel
	// "1" = Unknown order
	// "2" = Broker option
	TagCxlRejReason = 102
)

// ─────────────────────────────────────────────────
// SESSION/ADMIN TAGS — Used for session management
// ─────────────────────────────────────────────────

const (
	// TagEncryptMethod (98) — Encryption method for the session.
	// "0" = None (most common in modern setups that use TLS instead)
	TagEncryptMethod = 98

	// TagHeartBtInt (108) — Heartbeat interval in SECONDS.
	// Both sides agree on this during logon. If no messages are exchanged within
	// this interval, a Heartbeat message is automatically sent to confirm the
	// connection is still alive.
	// Example: 108=30 means "send a heartbeat every 30 seconds of inactivity"
	TagHeartBtInt = 108

	// TagTestReqID (112) — Used in TestRequest messages.
	// If one side hasn't received a heartbeat in time, it sends a TestRequest
	// with a unique ID. The other side must respond with a Heartbeat containing
	// the same TestReqID to prove it's still alive.
	TagTestReqID = 112

	// TagRefSeqNum (45) — Reference sequence number. Used in Reject messages
	// to indicate which message caused the rejection.
	TagRefSeqNum = 45

	// TagBeginSeqNo (7) — Starting sequence number for resend requests.
	// When a gap is detected, this tag specifies the first missing message.
	TagBeginSeqNo = 7

	// TagEndSeqNo (16) — Ending sequence number for resend requests.
	// "0" means "send everything from BeginSeqNo to the latest message".
	TagEndSeqNo = 16
)

// ─────────────────────────────────────────────────
// TRAILER TAGS — Always at the end of a message
// ─────────────────────────────────────────────────

const (
	// TagCheckSum (10) — ALWAYS the last field in any FIX message.
	// A 3-digit checksum (sum of all bytes mod 256) to verify data integrity.
	// Example: 10=128
	// If the checksum doesn't match, the message was corrupted in transit.
	TagCheckSum = 10
)

// ==============================================================================
// MESSAGE TYPE CONSTANTS (Tag 35 values)
// ==============================================================================
// These are the possible values for TagMsgType (35).
// They're divided into two categories:
//
// SESSION (Admin) messages — manage the connection itself
// APPLICATION (Business) messages — carry actual trading data

// ─── SESSION MESSAGE TYPES (manage the FIX connection) ───

const (
	// MsgTypeHeartbeat — Sent periodically to confirm the connection is alive.
	// If neither side has sent any messages within the HeartBtInt interval,
	// a Heartbeat is automatically sent. Think of it as a "ping".
	MsgTypeHeartbeat = "0"

	// MsgTypeTestRequest — "Are you still there?" message.
	// Sent when you haven't received anything (not even a heartbeat) from the
	// other side for HeartBtInt + "reasonable transmission time" seconds.
	// The other side MUST respond with a Heartbeat containing the same TestReqID.
	MsgTypeTestRequest = "1"

	// MsgTypeResendRequest — "I'm missing messages, please resend them."
	// Sent when a sequence number gap is detected. Specifies the range of
	// missing sequence numbers (BeginSeqNo to EndSeqNo).
	MsgTypeResendRequest = "2"

	// MsgTypeReject — "I received your message but it's invalid."
	// Sent when a message violates session-level rules (bad format, missing
	// required fields, etc.). NOT the same as a business rejection.
	MsgTypeReject = "3"

	// MsgTypeLogon — The FIRST message in any FIX session.
	// Both sides must exchange Logon messages to establish a session.
	// Contains the agreed heartbeat interval and optional authentication data.
	// Flow: Initiator sends Logon → Acceptor validates → Acceptor sends Logon back
	MsgTypeLogon = "A"

	// MsgTypeLogout — Gracefully terminates a FIX session.
	// Flow: One side sends Logout → Other side sends Logout back → Both disconnect
	// If the other side doesn't respond, disconnect after a timeout.
	MsgTypeLogout = "5"
)

// ─── APPLICATION MESSAGE TYPES (carry trading data) ───

const (
	// MsgTypeNewOrderSingle — "I want to buy/sell something!"
	// The most important business message. Sent by a trader/client to submit
	// a new order to an exchange or broker.
	// Required fields: ClOrdID, Symbol, Side, OrderQty, OrdType
	MsgTypeNewOrderSingle = "D"

	// MsgTypeExecutionReport — "Here's what happened to your order."
	// Sent by the exchange/broker back to the client. Used for:
	// - Acknowledging a new order (ExecType=0)
	// - Reporting a fill/partial fill (ExecType=1 or 2)
	// - Reporting a rejection (ExecType=8)
	// - Reporting a cancellation (ExecType=4)
	// This is the exchange's primary way of communicating order status.
	MsgTypeExecutionReport = "8"

	// MsgTypeOrderCancelRequest — "I changed my mind, cancel my order!"
	// Sent by the client to request cancellation of a previously submitted order.
	// The exchange will respond with either:
	// - An ExecutionReport with OrdStatus=4 (Canceled) if successful
	// - An OrderCancelReject if the cancel failed (e.g., order already filled)
	MsgTypeOrderCancelRequest = "F"

	// MsgTypeOrderCancelReject — "Sorry, I can't cancel your order."
	// Sent by the exchange when an OrderCancelRequest cannot be honored.
	// Common reasons: order already filled, unknown order, too late to cancel.
	MsgTypeOrderCancelReject = "9"
)

// ─── SIDE CONSTANTS (Tag 54 values) ───

const (
	SideBuy  = "1" // Buying shares
	SideSell = "2" // Selling shares you own
)

// ─── ORDER TYPE CONSTANTS (Tag 40 values) ───

const (
	OrdTypeMarket = "1" // Execute immediately at best available price
	OrdTypeLimit  = "2" // Execute only at the specified price or better
)

// ─── ORDER STATUS CONSTANTS (Tag 39 values) ───

const (
	OrdStatusNew             = "0" // Order accepted, pending execution
	OrdStatusPartiallyFilled = "1" // Some shares filled, rest still pending
	OrdStatusFilled          = "2" // All shares filled — order complete!
	OrdStatusCanceled        = "4" // Order was canceled
	OrdStatusRejected        = "8" // Order was rejected by the exchange
)

// ─── EXEC TYPE CONSTANTS (Tag 150 values) ───

const (
	ExecTypeNew          = "0" // Order accepted
	ExecTypePartialFill  = "1" // Partial fill occurred
	ExecTypeFill         = "2" // Full fill — order complete
	ExecTypeCanceled     = "4" // Order canceled
	ExecTypeRejected     = "8" // Order rejected
)

// ─── FIX VERSION ───

const (
	// BeginStringFIX42 — We use FIX 4.2 in this project because it's the most
	// widely used version and has the best documentation. FIX 4.4 is also common,
	// but 4.2 is simpler to learn with.
	BeginStringFIX42 = "FIX.4.2"
)

// ─── DELIMITER ───

const (
	// SOH (Start Of Header) — ASCII character 1.
	// This invisible character separates each tag=value pair in a FIX message.
	// In documentation, it's often shown as | or ^ for readability.
	// On the wire (actual TCP bytes), it's the byte 0x01.
	SOH = "\x01" // ASCII SOH character (byte value 1)
)
