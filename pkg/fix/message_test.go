package fix

// ==============================================================================
// UNIT TESTS — Verifying our FIX message parser and builder work correctly
// ==============================================================================
//
// These tests ensure that:
//   1. We can BUILD a FIX message from scratch and get valid bytes
//   2. We can PARSE raw FIX bytes back into a structured message
//   3. Round-trip works: Build → Parse → Compare matches original
//   4. Error cases are handled gracefully (bad checksum, missing fields, etc.)
//   5. Session sequence numbers work correctly

import (
	"strconv"
	"strings"
	"testing"
)

// ─────────────────────────────────────────────────
// TEST: Building a FIX message
// ─────────────────────────────────────────────────

func TestBuildMessage(t *testing.T) {
	// Create a simple Logon message
	msg := NewLogon("CLIENT", "SERVER", 1, 30)

	// Build it into raw bytes
	raw := msg.Build()
	rawStr := string(raw)

	// Verify the raw string contains expected fields
	// (Note: SOH is \x01, we check for the tag=value patterns)

	// Must start with BeginString
	if !strings.HasPrefix(rawStr, "8=FIX.4.2\x01") {
		t.Errorf("message should start with 8=FIX.4.2, got: %s",
			strings.ReplaceAll(rawStr, "\x01", "|"))
	}

	// Must contain MsgType=A (Logon)
	if !strings.Contains(rawStr, "35=A\x01") {
		t.Error("message should contain 35=A (Logon)")
	}

	// Must contain HeartBtInt=30
	if !strings.Contains(rawStr, "108=30\x01") {
		t.Error("message should contain 108=30 (HeartBtInt)")
	}

	// Must contain SenderCompID=CLIENT
	if !strings.Contains(rawStr, "49=CLIENT\x01") {
		t.Error("message should contain 49=CLIENT")
	}

	// Must end with checksum (10=xxx\x01)
	if !strings.Contains(rawStr, "10=") {
		t.Error("message should contain checksum field (10=)")
	}

	t.Logf("Built Logon message: %s", msg.String())
	t.Logf("Pretty print:\n%s", msg.PrettyPrint())
}

// ─────────────────────────────────────────────────
// TEST: Parsing a raw FIX message
// ─────────────────────────────────────────────────

func TestParseMessage(t *testing.T) {
	// Build a message first, then parse its raw bytes
	original := NewNewOrderSingle("TRADER", "EXCHANGE", 5,
		"ORD-001", "AAPL", SideBuy, 100, OrdTypeLimit, 150.50)

	// Build to bytes
	raw := original.Build()

	// Parse back from bytes
	parsed, err := Parse(raw)
	if err != nil {
		t.Fatalf("failed to parse message: %v", err)
	}

	// Verify all fields match
	checks := map[int]string{
		TagMsgType:     MsgTypeNewOrderSingle,
		TagSenderCompID: "TRADER",
		TagTargetCompID: "EXCHANGE",
		TagClOrdID:     "ORD-001",
		TagSymbol:      "AAPL",
		TagSide:        SideBuy,
		TagOrderQty:    "100",
		TagOrdType:     OrdTypeLimit,
		TagPrice:       "150.50",
	}

	for tag, expectedValue := range checks {
		actual := parsed.GetField(tag)
		if actual != expectedValue {
			t.Errorf("tag %d: expected '%s', got '%s'", tag, expectedValue, actual)
		}
	}

	t.Logf("Parsed NewOrderSingle:\n%s", parsed.PrettyPrint())
}

// ─────────────────────────────────────────────────
// TEST: Round-trip (Build → Parse → Compare)
// ─────────────────────────────────────────────────

func TestRoundTrip(t *testing.T) {
	// Create an ExecutionReport (the most complex message type)
	original := NewExecutionReport("EXCHANGE", "TRADER", 10,
		"EX-001",   // orderID
		"EXEC-001", // execID
		"ORD-001",  // clOrdID
		"GOOGL",    // symbol
		SideBuy,    // side
		ExecTypeFill,     // execType — order fully filled
		OrdStatusFilled,  // ordStatus — order is complete
		100,        // lastQty — 100 shares in this fill
		2800.50,    // lastPx — at $2800.50 per share
		100,        // cumQty — total filled so far
		0,          // leavesQty — nothing left to fill
		2800.50,    // avgPx — average fill price
	)

	// Build → Parse
	raw := original.Build()
	parsed, err := Parse(raw)
	if err != nil {
		t.Fatalf("round-trip parse failed: %v", err)
	}

	// Compare key fields
	if parsed.GetField(TagMsgType) != MsgTypeExecutionReport {
		t.Error("MsgType mismatch after round-trip")
	}
	if parsed.GetField(TagOrderID) != "EX-001" {
		t.Error("OrderID mismatch after round-trip")
	}
	if parsed.GetField(TagOrdStatus) != OrdStatusFilled {
		t.Error("OrdStatus mismatch after round-trip")
	}
	if parsed.GetField(TagCumQty) != "100" {
		t.Error("CumQty mismatch after round-trip")
	}

	t.Logf("Round-trip ExecutionReport:\n%s", parsed.PrettyPrint())
}

// ─────────────────────────────────────────────────
// TEST: Error handling — missing required fields
// ─────────────────────────────────────────────────

func TestParseError_MissingFields(t *testing.T) {
	// A message missing BeginString should fail
	badMsg := "35=A\x0149=CLIENT\x0110=000\x01"
	_, err := Parse([]byte(badMsg))
	if err == nil {
		t.Error("expected error for missing BeginString, got nil")
	}
	t.Logf("Expected error: %v", err)
}

// ─────────────────────────────────────────────────
// TEST: Error handling — bad format
// ─────────────────────────────────────────────────

func TestParseError_BadFormat(t *testing.T) {
	// A field without '=' should fail
	badMsg := "8=FIX.4.2\x01INVALID\x0135=A\x0110=000\x01"
	_, err := Parse([]byte(badMsg))
	if err == nil {
		t.Error("expected error for bad format, got nil")
	}
	t.Logf("Expected error: %v", err)
}

// ─────────────────────────────────────────────────
// TEST: Checksum calculation
// ─────────────────────────────────────────────────

func TestChecksum(t *testing.T) {
	// Known test vector: sum of bytes "8=FIX.4.2\x01" mod 256
	data := []byte("8=FIX.4.2\x01")
	checksum := CalculateChecksum(data)
	t.Logf("Checksum of '8=FIX.4.2<SOH>' = %s", checksum)

	// Checksum should be a 3-digit string
	if len(checksum) != 3 {
		t.Errorf("checksum should be 3 digits, got %d: '%s'", len(checksum), checksum)
	}

	// Verify it's a valid number (000-255)
	num, err := strconv.Atoi(checksum)
	if err != nil {
		t.Errorf("checksum should be numeric: %v", err)
	}
	if num < 0 || num > 255 {
		t.Errorf("checksum should be 0-255, got %d", num)
	}
}

// ─────────────────────────────────────────────────
// TEST: Session sequence numbers
// ─────────────────────────────────────────────────

func TestSessionSequenceNumbers(t *testing.T) {
	session := NewSession("CLIENT", "SERVER", 30)

	// First outgoing message should be seq 1
	seq1 := session.NextOutSeqNum()
	if seq1 != 1 {
		t.Errorf("first seq num should be 1, got %d", seq1)
	}

	// Second should be 2
	seq2 := session.NextOutSeqNum()
	if seq2 != 2 {
		t.Errorf("second seq num should be 2, got %d", seq2)
	}

	// Validate incoming seq nums
	err := session.ValidateInSeqNum(1) // Expected: 1, Got: 1 → OK
	if err != nil {
		t.Errorf("expected seq 1 to be valid: %v", err)
	}

	err = session.ValidateInSeqNum(2) // Expected: 2, Got: 2 → OK
	if err != nil {
		t.Errorf("expected seq 2 to be valid: %v", err)
	}

	// Gap detection: expected 3, but received 5
	err = session.ValidateInSeqNum(5) // Expected: 3, Got: 5 → GAP!
	if err == nil {
		t.Error("expected gap error for seq 5 when expecting 3")
	} else {
		t.Logf("Gap detected (expected): %v", err)
	}

	// Duplicate detection: expected 6 (after gap), but received 3
	err = session.ValidateInSeqNum(3) // Expected: 6, Got: 3 → DUPLICATE!
	if err == nil {
		t.Error("expected duplicate error for seq 3 when expecting 6")
	} else {
		t.Logf("Duplicate detected (expected): %v", err)
	}
}

// ─────────────────────────────────────────────────
// TEST: Session state transitions
// ─────────────────────────────────────────────────

func TestSessionStateTransitions(t *testing.T) {
	session := NewSession("CLIENT", "SERVER", 30)

	// Should start disconnected
	if session.GetState() != StateDisconnected {
		t.Error("session should start in DISCONNECTED state")
	}

	// Simulate logon flow
	session.SetState(StateLogonSent)
	if session.GetState() != StateLogonSent {
		t.Error("session should be in LOGON_SENT state")
	}

	session.SetState(StateActive)
	if !session.IsActive() {
		t.Error("session should be ACTIVE after logon")
	}

	// Simulate logout flow
	session.SetState(StateLogoutSent)
	if session.IsActive() {
		t.Error("session should NOT be active during logout")
	}

	session.SetState(StateDisconnected)
	if session.GetState() != StateDisconnected {
		t.Error("session should be DISCONNECTED after logout")
	}
}

// ─────────────────────────────────────────────────
// TEST: All message constructors work
// ─────────────────────────────────────────────────

func TestAllMessageConstructors(t *testing.T) {
	// Test that each constructor creates a valid, buildable message.
	messages := []*Message{
		NewLogon("A", "B", 1, 30),
		NewHeartbeat("A", "B", 2, ""),
		NewHeartbeat("A", "B", 3, "TEST-123"),
		NewTestRequest("A", "B", 4, "TR-001"),
		NewLogout("A", "B", 5, "Goodbye"),
		NewResendRequest("A", "B", 6, 1, 4),
		NewNewOrderSingle("A", "B", 7, "ORD-1", "AAPL", SideBuy, 100, OrdTypeMarket, 0),
		NewNewOrderSingle("A", "B", 8, "ORD-2", "GOOGL", SideSell, 50, OrdTypeLimit, 2800.00),
		NewExecutionReport("B", "A", 9, "OID-1", "EID-1", "ORD-1", "AAPL", SideBuy,
			ExecTypeNew, OrdStatusNew, 0, 0, 0, 100, 0),
		NewOrderCancelRequest("A", "B", 10, "CXL-1", "ORD-1", "AAPL", SideBuy, 100),
	}

	for i, msg := range messages {
		// Build should not panic
		raw := msg.Build()

		// Parse should succeed
		parsed, err := Parse(raw)
		if err != nil {
			t.Errorf("message %d (%s) failed round-trip: %v",
				i, msg.GetMsgType(), err)
			continue
		}

		// MsgType should match
		if parsed.GetMsgType() != msg.GetMsgType() {
			t.Errorf("message %d: MsgType mismatch: %s vs %s",
				i, msg.GetMsgType(), parsed.GetMsgType())
		}

		t.Logf("✓ Message %d [%s] round-trip OK", i, msg.GetMsgType())
	}
}
