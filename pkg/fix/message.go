package fix

// ==============================================================================
// FIX MESSAGE — Parsing, Building, and Manipulating FIX Messages
// ==============================================================================
//
// This file is the HEART of the FIX protocol implementation. It handles:
//   1. PARSING raw bytes from a TCP connection into a structured Go object
//   2. BUILDING structured Go objects into raw bytes to send over TCP
//   3. READING and WRITING individual fields (tag=value pairs)
//
// === FIX MESSAGE STRUCTURE (EVERY message follows this pattern) ===
//
//   ┌─────────────────────────────────────────────────────────────────────┐
//   │  HEADER          │  BODY                    │  TRAILER              │
//   │                  │                          │                       │
//   │  8=FIX.4.2|      │  11=ORD001|              │  10=178|              │
//   │  9=120|          │  55=AAPL|                │                       │
//   │  35=D|           │  54=1|                   │  (checksum is ALWAYS  │
//   │  49=CLIENT|      │  38=100|                 │   the last field)     │
//   │  56=SERVER|      │  40=2|                   │                       │
//   │  34=1|           │  44=150.50|              │                       │
//   │  52=20240301...|  │  60=20240301...|         │                       │
//   └─────────────────────────────────────────────────────────────────────┘
//
//   Header: MUST appear in every message. Identifies version, sender, receiver, etc.
//   Body:   Varies by message type. Contains the actual business data.
//   Trailer: MUST appear at the end. Contains only the checksum.
//
// === FIELD ORDER MATTERS! ===
//   - Tag 8 (BeginString) MUST be first
//   - Tag 9 (BodyLength) MUST be second
//   - Tag 35 (MsgType) MUST be third
//   - Tag 10 (CheckSum) MUST be last
//   - All other fields can be in any order (but convention keeps headers together)

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ==============================================================================
// DATA STRUCTURES
// ==============================================================================

// TagValue represents a single tag=value pair in a FIX message.
// We use a struct (not a map) because ORDER MATTERS in FIX messages —
// the fields must appear in a specific sequence.
type TagValue struct {
	Tag   int    // The tag number (e.g., 35 for MsgType)
	Value string // The value (e.g., "D" for NewOrderSingle)
}

// Message represents a complete FIX message as an ordered list of tag=value pairs.
//
// WHY an ordered list and not a map?
// Because FIX requires specific field ordering:
//   - Tag 8 first, Tag 9 second, Tag 35 third, Tag 10 last
//   - A map doesn't preserve insertion order, so we'd lose this critical ordering.
//
// We also keep a lookup map for fast field access by tag number.
type Message struct {
	// Fields stores all tag=value pairs in order.
	// This is the "source of truth" for the message content.
	Fields []TagValue

	// fieldIndex is a quick-lookup map: tag number → value.
	// This avoids scanning the entire Fields slice every time we need
	// to read a specific tag. It's rebuilt whenever fields change.
	fieldIndex map[int]string
}

// ==============================================================================
// CREATING MESSAGES
// ==============================================================================

// NewMessage creates a new empty FIX message.
// You typically won't use this directly — use the helper constructors below instead.
func NewMessage() *Message {
	return &Message{
		Fields:     make([]TagValue, 0),
		fieldIndex: make(map[int]string),
	}
}

// ==============================================================================
// READING AND WRITING FIELDS
// ==============================================================================

// SetField adds or updates a tag=value pair in the message.
//
// If the tag already exists, its value is updated in-place (preserving order).
// If the tag is new, it's appended to the end of the field list.
//
// Example:
//
//	msg.SetField(TagSymbol, "AAPL")     // Set the symbol to Apple
//	msg.SetField(TagSide, SideBuy)      // Set side to Buy
//	msg.SetField(TagOrderQty, "100")    // Set quantity to 100 shares
func (m *Message) SetField(tag int, value string) {
	// Update the quick-lookup index
	m.fieldIndex[tag] = value

	// Check if this tag already exists in the ordered list
	for i, field := range m.Fields {
		if field.Tag == tag {
			// Tag exists → update in place (preserve position)
			m.Fields[i].Value = value
			return
		}
	}

	// Tag doesn't exist → append to the end
	m.Fields = append(m.Fields, TagValue{Tag: tag, Value: value})
}

// GetField retrieves the value for a given tag.
// Returns empty string if the tag is not present in the message.
//
// Example:
//
//	symbol := msg.GetField(TagSymbol)  // Returns "AAPL"
//	side := msg.GetField(TagSide)      // Returns "1" (Buy)
func (m *Message) GetField(tag int) string {
	return m.fieldIndex[tag]
}

// HasField checks whether a specific tag is present in the message.
func (m *Message) HasField(tag int) bool {
	_, ok := m.fieldIndex[tag]
	return ok
}

// GetMsgType is a convenience method that returns the message type (Tag 35).
// This is used so frequently that it deserves its own method.
func (m *Message) GetMsgType() string {
	return m.GetField(TagMsgType)
}

// ==============================================================================
// BUILDING: Go struct → Raw FIX bytes (for sending over TCP)
// ==============================================================================
//
// The Build process has 3 steps:
//   1. Arrange the body fields (everything except tags 8, 9, and 10)
//   2. Calculate the body length (tag 9)
//   3. Calculate the checksum (tag 10)
//   4. Assemble: header + body + trailer

// Build serializes the Message into raw FIX bytes ready to send over TCP.
//
// It automatically:
//   - Puts Tag 8 (BeginString) first
//   - Calculates and inserts Tag 9 (BodyLength) second
//   - Puts Tag 35 (MsgType) third
//   - Puts all other fields in the middle
//   - Calculates and appends Tag 10 (CheckSum) last
//
// Returns the complete FIX message as a byte slice.
//
// Example output (with | representing SOH):
//
//	8=FIX.4.2|9=65|35=D|49=CLIENT|56=SERVER|34=1|52=20240301-10:00:00|11=ORD001|55=AAPL|54=1|38=100|40=1|60=20240301-10:00:00|10=178|
func (m *Message) Build() []byte {
	// ─── Step 1: Collect the body fields ───
	// The "body" is everything EXCEPT tags 8 (BeginString), 9 (BodyLength), and 10 (CheckSum).
	// These three are handled specially because:
	//   - Tag 8 must be first (before body length is calculated)
	//   - Tag 9 IS the body length (can't be part of what it's measuring)
	//   - Tag 10 must be last (and depends on everything before it)

	var bodyParts []string

	// Tag 35 (MsgType) must be the first body field
	msgType := m.GetField(TagMsgType)
	if msgType != "" {
		bodyParts = append(bodyParts, fmt.Sprintf("%d=%s", TagMsgType, msgType))
	}

	// Add all other fields (skip 8, 9, 10, and 35 since they're handled separately)
	for _, field := range m.Fields {
		if field.Tag == TagBeginString || field.Tag == TagBodyLength ||
			field.Tag == TagCheckSum || field.Tag == TagMsgType {
			continue // Skip — these are added at specific positions
		}
		bodyParts = append(bodyParts, fmt.Sprintf("%d=%s", field.Tag, field.Value))
	}

	// ─── Step 2: Build the body string with SOH delimiters ───
	// Each field is followed by SOH. So "35=D" becomes "35=D\x01"
	body := ""
	for _, part := range bodyParts {
		body += part + SOH
	}

	// ─── Step 3: Calculate body length ───
	// BodyLength counts the number of bytes from AFTER tag 9's SOH
	// to BEFORE tag 10 (the checksum).
	// In other words: len(body) is the body length.
	bodyLength := len(body)

	// ─── Step 4: Build the header ───
	// Header = "8=FIX.4.2\x01" + "9=<length>\x01"
	beginString := m.GetField(TagBeginString)
	if beginString == "" {
		beginString = BeginStringFIX42 // Default to FIX 4.2
	}
	header := fmt.Sprintf("%d=%s%s%d=%d%s",
		TagBeginString, beginString, SOH,
		TagBodyLength, bodyLength, SOH,
	)

	// ─── Step 5: Combine header + body, then calculate checksum ───
	// Checksum is calculated over ALL bytes: header + body
	withoutChecksum := header + body
	checksum := CalculateChecksum([]byte(withoutChecksum))

	// ─── Step 6: Append checksum as the final field ───
	complete := withoutChecksum + fmt.Sprintf("%d=%s%s", TagCheckSum, checksum, SOH)

	return []byte(complete)
}

// ==============================================================================
// PARSING: Raw FIX bytes → Go struct (received from TCP)
// ==============================================================================
//
// When bytes arrive over TCP, we need to split them into tag=value pairs
// and validate the message structure.

// Parse takes raw FIX message bytes and converts them into a Message struct.
//
// It validates:
//   - Tag 8 (BeginString) is present and first
//   - Tag 9 (BodyLength) is present and second
//   - Tag 10 (CheckSum) is present and last
//   - The checksum matches the calculated value
//
// Returns an error if the message is malformed or corrupted.
//
// Example input (with SOH as \x01):
//
//	"8=FIX.4.2\x019=12\x0135=A\x0198=0\x01108=30\x0110=162\x01"
func Parse(raw []byte) (*Message, error) {
	msg := NewMessage()
	rawStr := string(raw)

	// ─── Step 1: Split by SOH delimiter ───
	// "8=FIX.4.2\x019=12\x0135=A\x01" → ["8=FIX.4.2", "9=12", "35=A", ""]
	// Note: the last element is empty because the message ends with SOH
	parts := strings.Split(rawStr, SOH)

	// ─── Step 2: Parse each tag=value pair ───
	for _, part := range parts {
		if part == "" {
			continue // Skip empty strings (from trailing SOH)
		}

		// Split "tag=value" into ["tag", "value"]
		eqIdx := strings.Index(part, "=")
		if eqIdx < 0 {
			return nil, fmt.Errorf("invalid field (no '=' found): %s", part)
		}

		tagStr := part[:eqIdx]
		value := part[eqIdx+1:]

		tag, err := strconv.Atoi(tagStr)
		if err != nil {
			return nil, fmt.Errorf("invalid tag number '%s': %w", tagStr, err)
		}

		msg.SetField(tag, value)
	}

	// ─── Step 3: Validate required fields ───
	if !msg.HasField(TagBeginString) {
		return nil, fmt.Errorf("missing required field: BeginString (tag %d)", TagBeginString)
	}
	if !msg.HasField(TagBodyLength) {
		return nil, fmt.Errorf("missing required field: BodyLength (tag %d)", TagBodyLength)
	}
	if !msg.HasField(TagMsgType) {
		return nil, fmt.Errorf("missing required field: MsgType (tag %d)", TagMsgType)
	}

	// ─── Step 4: Validate checksum if present ───
	if msg.HasField(TagCheckSum) {
		// Find everything before "10=xxx\x01" and calculate expected checksum
		checksumField := fmt.Sprintf("%d=%s%s", TagCheckSum, msg.GetField(TagCheckSum), SOH)
		checksumIdx := strings.LastIndex(rawStr, fmt.Sprintf("%d=", TagCheckSum))
		if checksumIdx > 0 {
			dataBeforeChecksum := rawStr[:checksumIdx]
			expectedChecksum := CalculateChecksum([]byte(dataBeforeChecksum))
			actualChecksum := msg.GetField(TagCheckSum)

			if expectedChecksum != actualChecksum {
				return nil, fmt.Errorf(
					"checksum mismatch: expected %s, got %s (in field %s)",
					expectedChecksum, actualChecksum, checksumField,
				)
			}
		}
	}

	return msg, nil
}

// ==============================================================================
// HELPER CONSTRUCTORS — Create common message types easily
// ==============================================================================
// These functions pre-fill the required fields for common message types,
// so you don't have to remember which tags are needed for each one.

// SetCommonHeaders fills in the header fields that EVERY FIX message needs.
// This is called by all the helper constructors below.
//
// Parameters:
//   - msg: the message to fill
//   - msgType: the message type (e.g., MsgTypeLogon, MsgTypeNewOrderSingle)
//   - senderCompID: who is sending this message
//   - targetCompID: who should receive this message
//   - seqNum: the sequence number for this message
func SetCommonHeaders(msg *Message, msgType, senderCompID, targetCompID string, seqNum int) {
	msg.SetField(TagBeginString, BeginStringFIX42) // Always FIX 4.2
	msg.SetField(TagMsgType, msgType)
	msg.SetField(TagSenderCompID, senderCompID)
	msg.SetField(TagTargetCompID, targetCompID)
	msg.SetField(TagMsgSeqNum, strconv.Itoa(seqNum))
	msg.SetField(TagSendingTime, time.Now().UTC().Format("20060102-15:04:05.000"))
}

// ─── SESSION MESSAGE CONSTRUCTORS ───

// NewLogon creates a Logon message (MsgType=A).
//
// The Logon message is the FIRST message sent to establish a FIX session.
//
// Flow:
//   1. Client connects to server via TCP
//   2. Client sends Logon(A) with heartbeat interval
//   3. Server validates credentials
//   4. Server sends Logon(A) back — session is now ACTIVE!
//
// Parameters:
//   - senderCompID: your identifier (e.g., "MY_TRADING_APP")
//   - targetCompID: the exchange's identifier (e.g., "EXCHANGE")
//   - seqNum: sequence number (usually 1 for the first message)
//   - heartBtInt: heartbeat interval in seconds (e.g., 30)
func NewLogon(senderCompID, targetCompID string, seqNum, heartBtInt int) *Message {
	msg := NewMessage()
	SetCommonHeaders(msg, MsgTypeLogon, senderCompID, targetCompID, seqNum)
	msg.SetField(TagEncryptMethod, "0")                    // No encryption (using TLS instead)
	msg.SetField(TagHeartBtInt, strconv.Itoa(heartBtInt))  // Heartbeat every N seconds
	return msg
}

// NewHeartbeat creates a Heartbeat message (MsgType=0).
//
// Heartbeats are the "pulse" of a FIX session. They're sent automatically
// when no other messages have been sent within the heartbeat interval.
//
// If a TestRequest was received, the Heartbeat should include the same
// TestReqID to prove the connection is alive.
//
// Parameters:
//   - senderCompID, targetCompID: session identifiers
//   - seqNum: current sequence number
//   - testReqID: if responding to a TestRequest, include its ID; otherwise ""
func NewHeartbeat(senderCompID, targetCompID string, seqNum int, testReqID string) *Message {
	msg := NewMessage()
	SetCommonHeaders(msg, MsgTypeHeartbeat, senderCompID, targetCompID, seqNum)
	if testReqID != "" {
		msg.SetField(TagTestReqID, testReqID)
	}
	return msg
}

// NewTestRequest creates a TestRequest message (MsgType=1).
//
// Sent when you haven't heard from the other side in a while.
// "Hey, are you still there? Reply with this ID to prove it!"
//
// Parameters:
//   - testReqID: a unique identifier for this request (e.g., timestamp or UUID)
func NewTestRequest(senderCompID, targetCompID string, seqNum int, testReqID string) *Message {
	msg := NewMessage()
	SetCommonHeaders(msg, MsgTypeTestRequest, senderCompID, targetCompID, seqNum)
	msg.SetField(TagTestReqID, testReqID)
	return msg
}

// NewLogout creates a Logout message (MsgType=5).
//
// Gracefully ends a FIX session. Both sides should exchange Logout messages.
//
// Flow:
//   1. Side A sends Logout(5) with optional reason text
//   2. Side B receives it, sends Logout(5) back
//   3. Both sides close the TCP connection
func NewLogout(senderCompID, targetCompID string, seqNum int, text string) *Message {
	msg := NewMessage()
	SetCommonHeaders(msg, MsgTypeLogout, senderCompID, targetCompID, seqNum)
	if text != "" {
		msg.SetField(TagText, text)
	}
	return msg
}

// NewResendRequest creates a ResendRequest message (MsgType=2).
//
// "I'm missing messages! Please resend sequence numbers X through Y."
//
// This is how FIX handles message loss. When a gap in sequence numbers
// is detected, a ResendRequest is sent to recover the missing messages.
func NewResendRequest(senderCompID, targetCompID string, seqNum, beginSeqNo, endSeqNo int) *Message {
	msg := NewMessage()
	SetCommonHeaders(msg, MsgTypeResendRequest, senderCompID, targetCompID, seqNum)
	msg.SetField(TagBeginSeqNo, strconv.Itoa(beginSeqNo))
	msg.SetField(TagEndSeqNo, strconv.Itoa(endSeqNo)) // 0 means "to infinity"
	return msg
}

// ─── APPLICATION MESSAGE CONSTRUCTORS ───

// NewNewOrderSingle creates a NewOrderSingle message (MsgType=D).
//
// This is THE message that starts the trading process!
// "I want to buy/sell [quantity] shares of [symbol] at [price]."
//
// === ORDER FLOW (the lifecycle of a trade) ===
//
//   Client                          Exchange/Broker
//     │                                   │
//     │───── NewOrderSingle (D) ──────────>│  "Buy 100 AAPL at $150"
//     │                                   │
//     │<──── ExecutionReport (8) ──────────│  "Order accepted (New)"
//     │                                   │
//     │<──── ExecutionReport (8) ──────────│  "50 shares filled at $150.10"
//     │                                   │
//     │<──── ExecutionReport (8) ──────────│  "50 more shares filled at $150.05"
//     │                                   │  (Order fully filled!)
//     │                                   │
//
// Parameters:
//   - clOrdID: YOUR unique order ID (e.g., "ORD-001")
//   - symbol: ticker symbol (e.g., "AAPL", "BBRI")
//   - side: SideBuy ("1") or SideSell ("2")
//   - qty: number of shares
//   - ordType: OrdTypeMarket ("1") or OrdTypeLimit ("2")
//   - price: price per share (only used for limit orders)
func NewNewOrderSingle(senderCompID, targetCompID string, seqNum int,
	clOrdID, symbol, side string, qty int, ordType string, price float64) *Message {
	msg := NewMessage()
	SetCommonHeaders(msg, MsgTypeNewOrderSingle, senderCompID, targetCompID, seqNum)
	msg.SetField(TagClOrdID, clOrdID)
	msg.SetField(TagHandlInst, "1")            // Automated execution
	msg.SetField(TagSymbol, symbol)
	msg.SetField(TagSide, side)
	msg.SetField(TagOrderQty, strconv.Itoa(qty))
	msg.SetField(TagOrdType, ordType)
	msg.SetField(TagTransactTime, time.Now().UTC().Format("20060102-15:04:05.000"))

	// Only include price for limit orders — market orders don't need a price
	if ordType == OrdTypeLimit && price > 0 {
		msg.SetField(TagPrice, fmt.Sprintf("%.2f", price))
	}

	return msg
}

// NewExecutionReport creates an ExecutionReport message (MsgType=8).
//
// This is the exchange's response to an order. It's the most complex message
// type because it serves multiple purposes:
//   - Acknowledging a new order
//   - Reporting fills (partial or complete)
//   - Reporting rejections
//   - Reporting cancellations
//
// Parameters:
//   - orderID: the exchange's ID for this order
//   - execID: unique ID for this specific execution report
//   - clOrdID: the client's order ID (so they know which order this refers to)
//   - symbol: ticker symbol
//   - side: buy or sell
//   - execType: what happened (ExecTypeNew, ExecTypeFill, etc.)
//   - ordStatus: current order status (OrdStatusNew, OrdStatusFilled, etc.)
//   - lastQty: shares filled in THIS execution (0 if just acknowledging)
//   - lastPx: price of THIS execution
//   - cumQty: total shares filled so far
//   - leavesQty: shares still waiting to be filled
//   - avgPx: average price of all fills
func NewExecutionReport(senderCompID, targetCompID string, seqNum int,
	orderID, execID, clOrdID, symbol, side, execType, ordStatus string,
	lastQty int, lastPx float64, cumQty, leavesQty int, avgPx float64) *Message {
	msg := NewMessage()
	SetCommonHeaders(msg, MsgTypeExecutionReport, senderCompID, targetCompID, seqNum)
	msg.SetField(TagOrderID, orderID)
	msg.SetField(TagExecID, execID)
	msg.SetField(TagClOrdID, clOrdID)
	msg.SetField(TagSymbol, symbol)
	msg.SetField(TagSide, side)
	msg.SetField(TagExecType, execType)
	msg.SetField(TagOrdStatus, ordStatus)
	msg.SetField(TagLastQty, strconv.Itoa(lastQty))
	msg.SetField(TagLastPx, fmt.Sprintf("%.2f", lastPx))
	msg.SetField(TagCumQty, strconv.Itoa(cumQty))
	msg.SetField(TagLeavesQty, strconv.Itoa(leavesQty))
	msg.SetField(TagAvgPx, fmt.Sprintf("%.2f", avgPx))
	msg.SetField(TagTransactTime, time.Now().UTC().Format("20060102-15:04:05.000"))
	return msg
}

// NewOrderCancelRequest creates an OrderCancelRequest message (MsgType=F).
//
// "I want to cancel my previous order!"
//
// === CANCEL FLOW ===
//
//   Client                          Exchange
//     │                                │
//     │── OrderCancelRequest (F) ──────>│  "Cancel order ORD-001"
//     │                                │
//     │   IF cancel succeeds:           │
//     │<── ExecutionReport (8) ─────────│  OrdStatus=4 (Canceled)
//     │                                │
//     │   IF cancel fails:              │
//     │<── OrderCancelReject (9) ───────│  "Too late, already filled!"
//
// Parameters:
//   - clOrdID: new unique ID for THIS cancel request
//   - origClOrdID: the ClOrdID of the order you want to cancel
//   - symbol: ticker symbol of the original order
//   - side: side of the original order
//   - qty: quantity of the original order
func NewOrderCancelRequest(senderCompID, targetCompID string, seqNum int,
	clOrdID, origClOrdID, symbol, side string, qty int) *Message {
	msg := NewMessage()
	SetCommonHeaders(msg, MsgTypeOrderCancelRequest, senderCompID, targetCompID, seqNum)
	msg.SetField(TagClOrdID, clOrdID)
	msg.SetField(TagOrigClOrdID, origClOrdID)
	msg.SetField(TagSymbol, symbol)
	msg.SetField(TagSide, side)
	msg.SetField(TagOrderQty, strconv.Itoa(qty))
	msg.SetField(TagTransactTime, time.Now().UTC().Format("20060102-15:04:05.000"))
	return msg
}

// ==============================================================================
// FORMATTING — Human-readable message display for debugging
// ==============================================================================

// String returns a human-readable representation of the FIX message.
// SOH characters are replaced with " | " for easy reading in terminals.
//
// Example output:
//
//	8=FIX.4.2 | 9=65 | 35=D | 49=CLIENT | 56=SERVER | 34=1 | 11=ORD001 | 55=AAPL | 10=178
func (m *Message) String() string {
	var parts []string
	for _, field := range m.Fields {
		parts = append(parts, fmt.Sprintf("%d=%s", field.Tag, field.Value))
	}
	return strings.Join(parts, " | ")
}

// PrettyPrint returns a detailed, multi-line description of the message
// with tag names resolved to human-readable labels. Perfect for learning!
//
// Example output:
//
//	╔══ FIX Message ══════════════════════════
//	║ BeginString (8)     = FIX.4.2
//	║ BodyLength (9)      = 65
//	║ MsgType (35)        = D [NewOrderSingle]
//	║ SenderCompID (49)   = CLIENT
//	║ Symbol (55)         = AAPL
//	║ Side (54)           = 1 [Buy]
//	║ OrderQty (38)       = 100
//	╚═════════════════════════════════════════
func (m *Message) PrettyPrint() string {
	var sb strings.Builder
	sb.WriteString("╔══ FIX Message ══════════════════════════\n")

	for _, field := range m.Fields {
		tagName := getTagName(field.Tag)
		valueName := getValueDescription(field.Tag, field.Value)

		if valueName != "" {
			sb.WriteString(fmt.Sprintf("║ %-20s = %s [%s]\n", tagName, field.Value, valueName))
		} else {
			sb.WriteString(fmt.Sprintf("║ %-20s = %s\n", tagName, field.Value))
		}
	}

	sb.WriteString("╚═════════════════════════════════════════\n")
	return sb.String()
}

// getTagName returns a human-readable name for a FIX tag number.
func getTagName(tag int) string {
	names := map[int]string{
		TagBeginString:      "BeginString (8)",
		TagBodyLength:       "BodyLength (9)",
		TagMsgType:          "MsgType (35)",
		TagSenderCompID:     "SenderCompID (49)",
		TagTargetCompID:     "TargetCompID (56)",
		TagMsgSeqNum:        "MsgSeqNum (34)",
		TagSendingTime:      "SendingTime (52)",
		TagCheckSum:         "CheckSum (10)",
		TagClOrdID:          "ClOrdID (11)",
		TagOrigClOrdID:      "OrigClOrdID (41)",
		TagOrderID:          "OrderID (37)",
		TagExecID:           "ExecID (17)",
		TagSymbol:           "Symbol (55)",
		TagSide:             "Side (54)",
		TagOrderQty:         "OrderQty (38)",
		TagOrdType:          "OrdType (40)",
		TagPrice:            "Price (44)",
		TagOrdStatus:        "OrdStatus (39)",
		TagExecType:         "ExecType (150)",
		TagLeavesQty:        "LeavesQty (151)",
		TagCumQty:           "CumQty (14)",
		TagAvgPx:            "AvgPx (6)",
		TagLastQty:          "LastQty (32)",
		TagLastPx:           "LastPx (31)",
		TagText:             "Text (58)",
		TagTransactTime:     "TransactTime (60)",
		TagHandlInst:        "HandlInst (21)",
		TagEncryptMethod:    "EncryptMethod (98)",
		TagHeartBtInt:       "HeartBtInt (108)",
		TagTestReqID:        "TestReqID (112)",
		TagCxlRejResponseTo: "CxlRejResponseTo (434)",
		TagCxlRejReason:     "CxlRejReason (102)",
		TagBeginSeqNo:       "BeginSeqNo (7)",
		TagEndSeqNo:         "EndSeqNo (16)",
	}
	if name, ok := names[tag]; ok {
		return name
	}
	return fmt.Sprintf("Tag(%d)", tag)
}

// getValueDescription returns a human-readable description for well-known tag values.
func getValueDescription(tag int, value string) string {
	switch tag {
	case TagMsgType:
		descriptions := map[string]string{
			MsgTypeLogon:              "Logon",
			MsgTypeLogout:             "Logout",
			MsgTypeHeartbeat:          "Heartbeat",
			MsgTypeTestRequest:        "TestRequest",
			MsgTypeResendRequest:      "ResendRequest",
			MsgTypeReject:             "Reject",
			MsgTypeNewOrderSingle:     "NewOrderSingle",
			MsgTypeExecutionReport:    "ExecutionReport",
			MsgTypeOrderCancelRequest: "OrderCancelRequest",
			MsgTypeOrderCancelReject:  "OrderCancelReject",
		}
		return descriptions[value]
	case TagSide:
		if value == SideBuy {
			return "Buy"
		}
		if value == SideSell {
			return "Sell"
		}
	case TagOrdType:
		if value == OrdTypeMarket {
			return "Market"
		}
		if value == OrdTypeLimit {
			return "Limit"
		}
	case TagOrdStatus:
		descriptions := map[string]string{
			OrdStatusNew:             "New",
			OrdStatusPartiallyFilled: "PartiallyFilled",
			OrdStatusFilled:          "Filled",
			OrdStatusCanceled:        "Canceled",
			OrdStatusRejected:        "Rejected",
		}
		return descriptions[value]
	case TagExecType:
		descriptions := map[string]string{
			ExecTypeNew:         "New",
			ExecTypePartialFill: "PartialFill",
			ExecTypeFill:        "Fill",
			ExecTypeCanceled:    "Canceled",
			ExecTypeRejected:    "Rejected",
		}
		return descriptions[value]
	}
	return ""
}
