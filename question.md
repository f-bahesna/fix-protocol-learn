# FIX Protocol: Architecture & Real-World Flow

Here are the answers to your questions about how FIX works in the real world.

## 1. Acceptor vs. Initiator Roles
**Question:** Does the broker provide 2 servers (one acceptor, one initiator)?
**Answer:** Not exactly. In a FIX connection, there is only **one session**, but each side plays a specific role:

*   **The Broker (or Exchange)**: They provide an **Acceptor** server. They "accept" connections from many different clients. This server handles incoming orders and sends back execution reports (fills).
*   **The Client (Hedge Fund, Bank, or Trading Bot)**: They run the **Initiator**. They "initiate" the connection to the broker's IP and Port.
*   **The "Frontend"**: Usually, FIX isn't used for the web/mobile frontend itself. Instead, the frontend (like a React or Mobile app) talks to a **Backend Trading Engine**, and *that* backend engine is the **FIX Initiator** that connects to the Broker.
*   **Data Flow**: Usually, brokers provide two separate "ports":
    1.  **Order Entry Port** (FIX): For sending orders and receiving fills.
    2.  **Market Data Port** (FIX or Multicast/Binary): For receiving live ticker prices.

## 2. Real-World Backend Integration
**Question:** Should the acceptor connect to a third party or custodian?
**Answer:** **YES.** In a real production system, the FIX Acceptor is just the "communication layer" (the doorway). When an order hits the Acceptor, it triggers a chain of events behind the scenes:

1.  **Risk Engine**: The Broker checks "Does this client have enough money/shares for this order?"
2.  **Order Management System (OMS)**: The broker manages the order lifecycle.
3.  **Routing/Matching**:
    *   If it's an **Exchange**, the order goes to a **Matching Engine** to find a counterparty.
    *   If it's a **Broker**, they might route the order to another exchange (like NYSE or NASDAQ) via *another* FIX session.
4.  **Clearing & Settlement**: After a trade happens (a "Fill"), the system notifies a **Clearing House** and a **Custodian** to actually move the money and the shares between bank accounts.

## 3. Where the "Talk" Happens (Tag=Value)
**Question:** Where is the FIX protocol talking and where is the key=value message sent?
**Answer:** In the code I built for you, the actual "talking" happens in the **TCP Connection**.

*   **Mapping to Code**:
    *   **Outgoing**: Look at `pkg/fix/message.go` in the `Build()` method. It joins the tags and values using the `SOH` (Start Of Header, byte `0x01`) character.
    *   **Sending**: Look at `pkg/handler/initiator.go` (or `acceptor.go`) in the `sendMessage()` function. This is where `conn.Write(raw)` sends the bytes over the network.
    *   **Incoming**: Look at `readFIXMessage()` in the handlers — it reads bytes from the TCP stream until it sees the checksum tag (`10=...`).

### What the message looks like "on the wire":
If you used a network sniffer like Wireshark, the message would look like this (where `^` is the invisible `0x01` byte):

`8=FIX.4.2^9=112^35=D^49=TRADER_APP^56=EXCHANGE^34=12^52=20240303-13:09:00^11=ORD123^55=AAPL^54=1^38=100^40=1^10=157^`

*   `8=FIX.4.2` (Version)
*   `35=D` (New Order Single)
*   `49=TRADER_APP` (Sender)
*   `55=AAPL` (Ticker Symbol)
*   `10=157` (Checksum)
