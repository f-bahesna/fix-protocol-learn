package fix

// ==============================================================================
// FIX SESSION MANAGEMENT
// ==============================================================================
//
// A FIX "session" is a persistent, stateful connection between two parties.
// It ensures that messages are delivered reliably and in order — even if the
// TCP connection drops and reconnects.
//
// === SESSION LIFECYCLE (State Machine) ===
//
//   ┌──────────────┐
//   │ DISCONNECTED │◄─────────────────────────────────────────┐
//   └──────┬───────┘                                          │
//          │ TCP connect + send Logon                         │
//          ▼                                                  │
//   ┌──────────────┐                                          │
//   │  LOGON_SENT  │── Logon rejected or timeout ─────────────┤
//   └──────┬───────┘                                          │
//          │ Receive Logon response                           │
//          ▼                                                  │
//   ┌──────────────┐                                          │
//   │    ACTIVE    │── Send/receive business messages here!   │
//   │              │                                          │
//   │  (heartbeat  │                                          │
//   │   monitoring │                                          │
//   │   active)    │                                          │
//   └──────┬───────┘                                          │
//          │ Send Logout                                      │
//          ▼                                                  │
//   ┌──────────────┐                                          │
//   │ LOGOUT_SENT  │── Receive Logout response ───────────────┘
//   └──────────────┘
//
// === SEQUENCE NUMBERS: The Heart of Reliability ===
//
// Each side independently maintains TWO sequence number counters:
//   - Outgoing seq num: incremented for each message YOU send (1, 2, 3, ...)
//   - Expected incoming seq num: what you EXPECT the next message from them to be
//
// If you receive a message with seq num HIGHER than expected:
//   → Gap detected! Send ResendRequest for the missing messages
//
// If you receive a message with seq num LOWER than expected:
//   → Duplicate! The message was already processed (ignore or handle specially)
//
// This mechanism guarantees that NO messages are lost, even if the network
// connection drops temporarily.

import (
	"fmt"
	"sync"
	"time"
)

// SessionState represents the current state of the FIX session.
type SessionState int

const (
	// StateDisconnected — No active connection. Initial state.
	StateDisconnected SessionState = iota

	// StateLogonSent — We've sent a Logon message and are waiting for a response.
	// If we don't get a Logon back within a timeout, we disconnect.
	StateLogonSent

	// StateActive — Session is fully established! We can send/receive business messages.
	// Heartbeat monitoring is active in this state.
	StateActive

	// StateLogoutSent — We've sent a Logout and are waiting for a Logout response.
	// After receiving the response (or timeout), we move to Disconnected.
	StateLogoutSent
)

// String returns a human-readable name for the session state.
func (s SessionState) String() string {
	switch s {
	case StateDisconnected:
		return "DISCONNECTED"
	case StateLogonSent:
		return "LOGON_SENT"
	case StateActive:
		return "ACTIVE"
	case StateLogoutSent:
		return "LOGOUT_SENT"
	default:
		return "UNKNOWN"
	}
}

// Session tracks the state of a FIX session between two counterparties.
//
// Think of it like a phone call:
//   - SenderCompID is YOUR phone number
//   - TargetCompID is THEIR phone number
//   - OutSeqNum is how many messages YOU'VE sent
//   - InSeqNum is how many messages you EXPECT to receive next
//   - HeartBtInt is how often you check if the line is still connected
type Session struct {
	// ─── Identity ───
	SenderCompID string // Who am I? (e.g., "BROKER_A")
	TargetCompID string // Who am I talking to? (e.g., "EXCHANGE_X")

	// ─── Sequence Numbers ───
	// These are the MOST CRITICAL fields for reliable message delivery.
	OutSeqNum int // Next outgoing message will use this number
	InSeqNum  int // We expect the next incoming message to have this number

	// ─── Session Configuration ───
	HeartBtInt int          // Heartbeat interval in seconds
	State      SessionState // Current session state

	// ─── Timing ───
	LastSentTime     time.Time // When did we last send ANY message?
	LastReceivedTime time.Time // When did we last receive ANY message?

	// ─── Thread Safety ───
	// Multiple goroutines may access the session simultaneously
	// (e.g., heartbeat timer + message handler), so we need a mutex.
	mu sync.Mutex

	// ─── Callbacks ───
	// These functions are called when specific events happen.
	// The handler (acceptor or initiator) sets these up.
	OnMessageReceived func(msg *Message)  // Called for every received message
	OnDisconnect      func(reason string) // Called when session disconnects
}

// NewSession creates a new FIX session with initial state.
//
// Parameters:
//   - senderCompID: your identifier
//   - targetCompID: the counterparty's identifier
//   - heartBtInt: heartbeat interval in seconds (typically 30)
func NewSession(senderCompID, targetCompID string, heartBtInt int) *Session {
	return &Session{
		SenderCompID: senderCompID,
		TargetCompID: targetCompID,
		OutSeqNum:    1, // First message is always sequence number 1
		InSeqNum:     1, // We expect the first message from them to be 1
		HeartBtInt:   heartBtInt,
		State:        StateDisconnected,
	}
}

// ==============================================================================
// SEQUENCE NUMBER MANAGEMENT
// ==============================================================================

// NextOutSeqNum returns the next outgoing sequence number and increments it.
//
// This is called every time we SEND a message:
//   msg.SetField(TagMsgSeqNum, strconv.Itoa(session.NextOutSeqNum()))
//
// Thread-safe (uses mutex).
func (s *Session) NextOutSeqNum() int {
	s.mu.Lock()
	defer s.mu.Unlock()

	seqNum := s.OutSeqNum
	s.OutSeqNum++
	return seqNum
}

// ValidateInSeqNum checks if an incoming message has the expected sequence number.
//
// Returns:
//   - nil: sequence number is correct ✓
//   - error with "gap": sequence number is HIGHER than expected (messages were lost)
//   - error with "duplicate": sequence number is LOWER than expected (already seen)
//
// === EXAMPLES ===
//
//   Expected: 5
//   Received: 5  → nil (perfect!)
//   Received: 8  → error "sequence gap: expected 5, got 8" (messages 5,6,7 are missing!)
//   Received: 3  → error "duplicate: expected 5, got 3" (already processed)
func (s *Session) ValidateInSeqNum(receivedSeqNum int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if receivedSeqNum > s.InSeqNum {
		// GAP DETECTED! Messages were lost.
		// In a real implementation, we'd send a ResendRequest here.
		expected := s.InSeqNum
		s.InSeqNum = receivedSeqNum + 1 // Accept the gap for now
		return fmt.Errorf("sequence gap: expected %d, got %d (missing %d messages)",
			expected, receivedSeqNum, receivedSeqNum-expected)
	}

	if receivedSeqNum < s.InSeqNum {
		// DUPLICATE! This message was already processed.
		return fmt.Errorf("duplicate message: expected %d, got %d", s.InSeqNum, receivedSeqNum)
	}

	// Perfect! Sequence number matches.
	s.InSeqNum++
	return nil
}

// GetExpectedInSeqNum returns the currently expected incoming sequence number.
func (s *Session) GetExpectedInSeqNum() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.InSeqNum
}

// ==============================================================================
// SESSION STATE MANAGEMENT
// ==============================================================================

// SetState transitions the session to a new state.
//
// State transitions are logged for debugging. In production FIX engines,
// invalid transitions would be rejected (e.g., ACTIVE → LOGON_SENT is invalid).
func (s *Session) SetState(newState SessionState) {
	s.mu.Lock()
	defer s.mu.Unlock()

	oldState := s.State
	s.State = newState
	fmt.Printf("  📍 Session state: %s → %s\n", oldState, newState)
}

// GetState returns the current session state.
func (s *Session) GetState() SessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.State
}

// IsActive returns true if the session is in the ACTIVE state.
func (s *Session) IsActive() bool {
	return s.GetState() == StateActive
}

// ==============================================================================
// HEARTBEAT MONITORING
// ==============================================================================

// UpdateLastSentTime records that we just sent a message.
func (s *Session) UpdateLastSentTime() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.LastSentTime = time.Now()
}

// UpdateLastReceivedTime records that we just received a message.
func (s *Session) UpdateLastReceivedTime() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.LastReceivedTime = time.Now()
}

// NeedsHeartbeat checks if we need to send a heartbeat.
//
// A heartbeat should be sent if we haven't sent ANY message
// within the HeartBtInt interval. This keeps the connection alive.
//
// Returns true if it's time to send a heartbeat.
func (s *Session) NeedsHeartbeat() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.State != StateActive {
		return false
	}

	// If we haven't sent anything for longer than HeartBtInt, send a heartbeat
	return time.Since(s.LastSentTime) >= time.Duration(s.HeartBtInt)*time.Second
}

// NeedsTestRequest checks if we should send a TestRequest because we haven't
// heard from the other side in too long.
//
// The rule: if we haven't received ANY message for HeartBtInt + some grace period,
// send a TestRequest. If they still don't respond, disconnect.
//
// Returns true if we should send a TestRequest.
func (s *Session) NeedsTestRequest() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.State != StateActive {
		return false
	}

	// Add a grace period (HeartBtInt * 1.5) before sending TestRequest
	gracePeriod := time.Duration(float64(s.HeartBtInt)*1.5) * time.Second
	return time.Since(s.LastReceivedTime) >= gracePeriod
}

// ShouldDisconnect checks if we should disconnect due to communication failure.
//
// If we haven't received anything for HeartBtInt * 3, the connection is dead.
//
// Returns true if we should disconnect.
func (s *Session) ShouldDisconnect() bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.State != StateActive {
		return false
	}

	// If we haven't heard anything for 3x the heartbeat interval, give up
	timeout := time.Duration(s.HeartBtInt*3) * time.Second
	return time.Since(s.LastReceivedTime) >= timeout
}
