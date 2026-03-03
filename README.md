# 📈 Learn FIX Protocol with Go

A **from-scratch** implementation of the FIX (Financial Information eXchange) protocol in Go for learning purposes. No external FIX libraries — just raw TCP, byte parsing, and trading logic.

## 🤔 What is FIX Protocol?

**FIX** is the standard communication protocol used by stock exchanges, brokers, and institutional traders worldwide since 1992. It's how trading systems talk to each other.

Think of it as **HTTP for trading** — but purpose-built for speed, reliability, and financial data.

**Who uses FIX?**
- Stock exchanges (NYSE, NASDAQ, IDX)
- Brokers (Goldman Sachs, Morgan Stanley)
- Hedge funds and algorithmic trading systems
- Market data providers (Bloomberg, Reuters)

## 📦 Project Structure

```
learn-fix-protocol/
├── pkg/fix/                      # Core FIX protocol library
│   ├── tags.go                   # All FIX tag constants with explanations
│   ├── checksum.go               # Checksum calculation (message integrity)
│   ├── message.go                # Message parsing, building, and constructors
│   ├── message_test.go           # Unit tests
│   └── session.go                # Session state machine & sequence numbers
├── pkg/handler/
│   ├── acceptor.go               # Server (exchange simulator)
│   └── initiator.go              # Client (trading terminal)
├── cmd/
│   ├── server/main.go            # Run the exchange server
│   └── client/main.go            # Run the interactive trading client
└── examples/
    ├── scenario_rejected_order.go    # Order rejection demo
    ├── scenario_sequence_gap.go      # Sequence gap detection demo
    ├── scenario_heartbeat_timeout.go # Heartbeat monitoring demo
    ├── scenario_order_cancel.go      # Cancel rejection demo
    └── scenario_partial_fill.go      # Partial fill execution demo
```

## 🏗️ FIX Message Structure

Every FIX message is a series of `tag=value` pairs separated by SOH (ASCII 0x01):

```
8=FIX.4.2 | 9=65 | 35=D | 49=CLIENT | 56=EXCHANGE | 34=2 | 11=ORD001 | 55=AAPL | 54=1 | 38=100 | 40=1 | 10=178
```

### Three Parts of Every Message

| Part | Tags | Purpose |
|------|------|---------|
| **Header** | 8 (BeginString), 9 (BodyLength), 35 (MsgType), 49 (SenderCompID), 56 (TargetCompID), 34 (MsgSeqNum) | Identifies the message and routing |
| **Body** | Varies by message type | The actual business data |
| **Trailer** | 10 (CheckSum) | Data integrity verification |

### Key Tags Reference

| Tag | Name | Example | Description |
|-----|------|---------|-------------|
| 8 | BeginString | `FIX.4.2` | FIX protocol version |
| 9 | BodyLength | `120` | Byte count of body |
| 35 | MsgType | `D` | Message type (see below) |
| 49 | SenderCompID | `TRADER_APP` | Who is sending |
| 56 | TargetCompID | `EXCHANGE` | Who should receive |
| 34 | MsgSeqNum | `5` | Sequential message number |
| 11 | ClOrdID | `ORD-001` | Client's order ID |
| 55 | Symbol | `AAPL` | Ticker symbol |
| 54 | Side | `1`=Buy, `2`=Sell | Buy or sell |
| 38 | OrderQty | `100` | Number of shares |
| 40 | OrdType | `1`=Market, `2`=Limit | Order type |
| 44 | Price | `150.50` | Limit price |
| 39 | OrdStatus | `0`=New, `2`=Filled, `8`=Rejected | Current status |
| 10 | CheckSum | `178` | Integrity check |

### Message Types

**Session (Admin) Messages:**
| MsgType | Name | Purpose |
|---------|------|---------|
| `A` | Logon | Start a FIX session |
| `5` | Logout | End a FIX session |
| `0` | Heartbeat | "I'm alive" ping |
| `1` | TestRequest | "Are you alive?" |
| `2` | ResendRequest | "I missed messages, resend!" |
| `3` | Reject | "Your message is invalid" |

**Application (Business) Messages:**
| MsgType | Name | Purpose |
|---------|------|---------|
| `D` | NewOrderSingle | Submit an order to buy/sell |
| `8` | ExecutionReport | Order status update (fills, rejections) |
| `F` | OrderCancelRequest | Cancel an existing order |
| `9` | OrderCancelReject | Cancel request denied |

## 🔄 Session Lifecycle

```
Client (Initiator)                Exchange (Acceptor)
     │                                   │
     │══════ SESSION SETUP ═══════════════│
     │                                   │
     │──── TCP Connect ─────────────────►│
     │──── Logon (A) ──────────────────►│  seq=1
     │◄─── Logon (A) ──────────────────│  seq=1
     │                                   │
     │══════ TRADING ════════════════════│
     │                                   │
     │──── NewOrderSingle (D) ─────────►│  "Buy 100 AAPL"
     │◄─── ExecutionReport (8) ────────│  "Order accepted"
     │◄─── ExecutionReport (8) ────────│  "Filled @ $150"
     │                                   │
     │──── Heartbeat (0) ──────────────►│  (every 30s)
     │◄─── Heartbeat (0) ──────────────│
     │                                   │
     │══════ SESSION END ════════════════│
     │                                   │
     │──── Logout (5) ─────────────────►│
     │◄─── Logout (5) ─────────────────│
     │──── TCP Close ──────────────────►│
```

## 🚀 Quick Start

### 1. Run Unit Tests

```bash
go test ./pkg/fix/ -v
```

### 2. Run the Server (Exchange Simulator)

```bash
go run ./cmd/server/
```

You'll see:
```
╔═══════════════════════════════════════════════════════════════╗
║  🏦 FIX Acceptor (Exchange) started on :9876
║  📋 CompID: EXCHANGE
║  💓 Heartbeat interval: 30 seconds
║  ⏳ Waiting for connections...
╚═══════════════════════════════════════════════════════════════╝
```

### 3. Run the Client (in another terminal)

```bash
go run ./cmd/client/
```

You'll get an interactive menu to send different order types!

### 4. Run Example Scenarios

Each scenario demonstrates a specific FIX issue:

```bash
# Scenario 1: Order gets rejected (qty too large)
go run ./examples/rejected_order/

# Scenario 2: Sequence number gap detection
go run ./examples/sequence_gap/

# Scenario 3: Heartbeat monitoring & TestRequest
go run ./examples/heartbeat_timeout/

# Scenario 4: Cancel a filled order (gets rejected)
go run ./examples/order_cancel/

# Scenario 5: Large order filled in chunks (partial fills)
go run ./examples/partial_fill/
```

## 📋 Example Scenarios Explained

### 1. 🔴 Rejected Order
**Issue:** Client sends order with qty=99,999 → Exchange rejects it (limit: 10,000)  
**Learning:** Exchanges validate orders and reject invalid ones through ExecutionReport

### 2. 🔢 Sequence Number Gap
**Issue:** Messages lost → sequence numbers don't match → gap detected  
**Learning:** FIX guarantees reliable delivery via seq num tracking + ResendRequest

### 3. 💓 Heartbeat Timeout
**Issue:** No messages for too long → TestRequest sent → must respond or disconnect  
**Learning:** Heartbeats prevent zombie connections; critical for live trading

### 4. 🚫 Cancel Rejection
**Issue:** Try to cancel a filled order → "Too late, already filled!"  
**Learning:** Order lifecycle rules — can only cancel active orders

### 5. 📊 Partial Fills
**Issue:** Large order (5000 shares) filled in 3 chunks over time  
**Learning:** Track CumQty/LeavesQty across multiple ExecutionReports

## 📚 Further Reading

- [FIX Protocol Official Site](https://www.fixtrading.org/)
- [FIX 4.2 Specification](https://www.fixtrading.org/standards/fix-4-2/)
- [QuickFIX/Go (Production Library)](https://github.com/quickfixgo/quickfix)
- [FIX Tag Reference](https://www.onixs.biz/fix-dictionary.html)
