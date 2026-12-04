# CSC 423 Assignment Report: Multi-User Real-Time Chat Application Using TCP Socket Programming (Go)

## 1. Overview & System Architecture

This project implements a multi-user, real-time web chat application in **Go (Golang)** using Go's `net/http` TCP server and `github.com/gorilla/websocket` in a single server file (`main.go`).

### Core Capabilities Implemented

- **Multi-Client Concurrent TCP/WebSocket Server (`main.go`)**: Listens on TCP port `8080` (`http.ListenAndServe`), upgrades each browser connection at `/ws/{room}?username=...` to a WebSocket over the same TCP socket, and runs each client concurrently using goroutines and channels.
- **User Identification**: Clients pass a `username` query parameter (defaulting to `"Anonymous"` if empty), which is attached to every chat, join, and leave message.
- **Real-Time Group & Room Messaging**: Users can join any room (e.g., `general`, `random`, or a private room name for 1-to-1 chat). Messages sent in a room are broadcast in real time to all connected clients in that room.
- **Connection & Disconnection Handling**: Broadcasts `"join"` notices when a user connects and `"leave"` notices when a user disconnects (closing the tab, clicking Leave, or network drop), cleaning up the room map and closing channels/sockets automatically.
- **Structured JSON Messaging Protocol**:
  - Client -> Server: `{ "content": "Hello!" }`
  - Server -> Client: `{ "sender": "Alice", "content": "Hello!", "msg_type": "chat" | "join" | "leave", "timestamp": "HH:MM:SS" }`

---

## 2. Transport-Layer Concepts Used in This Implementation

### 2.1 Relationship Between WebSockets and TCP

Web browsers do not allow JavaScript to open raw TCP sockets directly for security reasons. Instead, browsers use the **WebSocket API (RFC 6455)**, which runs **directly over a single persistent TCP connection**:

1. **TCP 3-Way Handshake**: The browser establishes a standard TCP connection (`SYN` -> `SYN-ACK` -> `ACK`) to the Go server on port `8080`.
2. **HTTP/1.1 Protocol Upgrade**: Over that TCP connection, the browser sends an HTTP `GET /ws/general?username=Alice` request with `Upgrade: websocket`, `Connection: Upgrade`, and `Sec-WebSocket-Key`.
3. **WebSocket Upgrade (`upgrader.Upgrade` in `main.go`)**: `gorilla/websocket` hijacks the underlying TCP `net.Conn`, validates the handshake key, and responds with `HTTP/1.1 101 Switching Protocols` over the TCP socket.
4. **Full-Duplex Framing Over TCP**: After the upgrade, HTTP is no longer used. Both peers exchange lightweight WebSocket frames simultaneously in both directions over the **same TCP socket** until closed.

### 2.2 TCP Byte-Stream Framing & Concurrency

- **Message Framing**: TCP delivers an unstructured byte stream, so `gorilla/websocket` handles RFC 6455 frame boundaries (masking, payload lengths, and control frames) automatically on top of the TCP stream.
- **Concurrency with Goroutines & Channels**: Each client has a dedicated reader loop (`conn.ReadMessage()`) and a background writer goroutine draining a buffered `client.send` channel (`chan []byte`). A `sync.Mutex` (`roomsMu`) safely synchronizes room membership across all active TCP connections.

---

## 3. TCP vs. UDP Analysis

### 1. Why is TCP suitable for chat applications?

Text chat requires **accuracy, completeness, and chronological order** over raw transmission speed. Dropping a single word can invert the meaning of a message, and out-of-order messages make multi-user conversations confusing. TCP is ideal for chat because:
- **No silent message loss**: Automatic acknowledgments and retransmissions ensure every message and every byte of JSON arrives intact.
- **Preserved order**: Sequence numbers guarantee messages appear in the exact order they were sent.
- **Persistent sessions**: TCP's connection-oriented state tracks active users and reliably signals disconnections.
- **Intact framing**: WebSocket frames and JSON payloads would break if bytes were dropped or corrupted; TCP's checksum and ordered byte stream keep them intact.

---

### 2. What guarantees does TCP provide?

1. **Reliable Delivery**: Every byte is numbered and acknowledged (`ACK`). Unacknowledged segments are retransmitted automatically.
2. **In-Order Delivery**: Out-of-order segments are buffered and reassembled in sequence-number order before reaching the application.
3. **Error Detection (Data Integrity)**: A 16-bit checksum detects corrupted segments, which are discarded and retransmitted.
4. **Flow Control**: The receiver advertises its available buffer window (`rwnd`) so a fast sender does not overwhelm a slow receiver.
5. **Congestion Control**: Slow Start, Congestion Avoidance, Fast Retransmit, and Fast Recovery dynamically adjust the sending rate (`cwnd`) to avoid saturating the network.

---

### 3. What are the differences between TCP and UDP?

| Feature | TCP (Transmission Control Protocol) | UDP (User Datagram Protocol) |
|---|---|---|
| **Connection Model** | Connection-oriented (3-way handshake) | Connectionless (no handshake) |
| **Reliability** | Guaranteed delivery via ACKs and retransmission | Best-effort; lost packets are not retransmitted |
| **Ordering** | Strict in-order byte-stream delivery | No ordering guarantee |
| **Data Unit** | Continuous byte stream (needs app framing) | Discrete datagrams (message boundaries preserved) |
| **Header Size** | 20–60 bytes | 8 bytes fixed |
| **Flow & Congestion Control** | Built-in (`rwnd`, `cwnd`) | None |
| **Latency** | Slightly higher (handshake, ACKs, head-of-line blocking) | Lower latency and minimal overhead |
| **Common Uses** | Chat, WebSockets, HTTP/HTTPS, SSH, file transfer | Voice/video calls, live streaming, DNS, online gaming |

---

### 4. Which chat features could use UDP?

While text messaging requires TCP, **latency-sensitive or ephemeral** chat features can use UDP (typically via WebRTC/RTP or QUIC):
- **Voice and Video Calls**: Dropping a few milliseconds of audio is preferable to freezing the call while waiting for a TCP retransmission.
- **Screen Sharing / Live Video**: Newer video frames immediately make older lost frames obsolete.
- **Ephemeral Typing Indicators & Presence Pings**: If one update is lost, another arrives shortly after.
- **Live Reactions / Collaborative Cursors**: High-frequency transient updates where freshness matters more than guaranteed delivery.

---

### 5. What happens when UDP messages are lost or arrive out of order?

UDP has **no sequence numbers, no ACKs, no retransmission timers, and no reordering buffer**, so the transport layer does nothing to recover:
- **Lost Messages**: Dropped or corrupted datagrams vanish silently; neither sender nor receiver is notified, causing missing chat messages.
- **Out-of-Order Arrival**: Because IP packets can take different routes, Datagram #2 may arrive before Datagram #1, displaying replies before the original messages.
- **Duplicates**: Network anomalies can deliver the same datagram twice.

To fix any of these over UDP, the application itself must manually implement sequence numbers, ACKs, retries, deduplication, and reordering.

---

### 6. How do sockets and port numbers enable communication?

An **IP address** identifies a machine on a network, while a **port number** (`0–65535`) identifies a specific program on that machine. A **socket** combines an IP address, a port number, and a transport protocol (`TCP` or `UDP`).

When multiple chat users connect to our Go server:
1. The server binds a listening TCP socket to port `8080`.
2. Each connecting browser is automatically assigned a unique **ephemeral port** by its OS (e.g., `54122`, `54125`).
3. The OS kernel uniquely identifies each TCP connection by its **4-tuple**:
   `{ Client IP, Client Ephemeral Port, Server IP, Server Port }`
   - Alice: `(127.0.0.1, 54122, 127.0.0.1, 8080)`
   - Bob: `(127.0.0.1, 54125, 127.0.0.1, 8080)`
4. Even though both connect to server port `8080`, their distinct client ports let the OS demultiplex incoming TCP packets to the exact `net.Conn` handled by each client's goroutine.

---

### 7. What happens when a TCP client disconnects?

A TCP client can disconnect in three ways:

1. **Graceful Disconnection (4-Way `FIN` Handshake)**:
   - Clicking **Leave** or closing the tab sends a WebSocket `Close` frame (`0x8`) followed by a TCP `FIN` packet.
   - `conn.ReadMessage()` in `main.go` returns a close error, ending the read loop and closing the underlying TCP socket (sending the server's TCP `FIN`).
   - The client sends the final `ACK` and briefly enters `TIME_WAIT` before fully closing.

2. **Abrupt Disconnection (TCP `RST`)**:
   - If the client process crashes or destroys its socket, the client OS sends a TCP `RST` (Reset) packet immediately.
   - `conn.ReadMessage()` returns a connection-reset error and exits the read loop.

3. **Silent Network Drop (Half-Open Connection)**:
   - If the client loses power or Wi-Fi without sending `FIN` or `RST`, the OS-level TCP keep-alive / write failure eventually closes the socket, causing `conn.ReadMessage()` to return an error.

In all three cases, `handleSocket` in `main.go` removes the client from `rooms[room]`, closes `client.send` and `conn`, and broadcasts a `"leave"` JSON message to everyone remaining in the room.

---

## 4. Separate UDP vs. TCP Comparison Experiment (`cmd/compare`)

To compare UDP and TCP empirically without modifying or replacing the TCP/WebSocket chat server in `main.go`, a separate comparison tool was built under `cmd/compare/`:

- `cmd/compare/protocol.go` — shared numbered JSON message format (`seq`, `sent_ns`, `payload`) and delivery/ordering/latency percentile tracker (`Summary`, `Tracker`).
- `cmd/compare/udp.go` — standalone UDP receiver/sender (`ReceiveUDP`, `SendUDP`) and a real UDP-to-UDP impairment proxy (`StartUDPImpairmentProxy`) that drops, delays/reorders, or duplicates datagrams using a deterministic PRNG seed.
- `cmd/compare/tcp.go` — standalone newline-framed TCP receiver/sender (`ReceiveTCP`, `SendTCP`), plus empirical demonstrations of TCP stream coalescing/splitting (`RunTCPFramingDemo`) and abrupt connection failure (`RunTCPFailureDemo`).
- `cmd/compare/main.go` — CLI runner supporting `benchmark`, `udp-receiver`, `udp-sender`, `udp-proxy`, `tcp-receiver`, and `tcp-sender` modes.
- `cmd/compare/compare_test.go` — automated integration tests verifying baseline 100-message delivery, UDP controlled loss/reordering, TCP framing recovery, and TCP abrupt-`RST` loss after `Write()` success.

### 4.1 Experimental Setup & Recorded Results

Command executed (Go 1.26.3 on `windows/amd64`, loopback `127.0.0.1`, `120` numbered messages per run, `2ms` send interval, `>=64B` payload, `seed=42`):

```bash
go test -v ./...
go run ./cmd/compare -count 120
```

| Protocol & Condition | Sent | Received (Total / Unique) | Lost (%) | In-Order / Out-of-Order | Latency (µs): min / mean / p50 / p95 / p99 / max | Observed Recovery |
|---|---:|---:|---:|---:|---|---|
| **UDP — Baseline (0% injected loss)** | 120 | 120 / 120 | 0 (0.00%) | 120 / 0 | 0.0 / 2019.1 / 82.0 / 9175.3 / 43045.1 / 58936.7 | None (best-effort; 0% loopback loss) |
| **TCP — Baseline (0% injected loss, `\n`-framed)** | 120 | 120 / 120 | 0 (0.00%) | 120 / 0 | 0.0 / 1623.6 / 0.0 / 6923.5 / 23323.7 / 49186.4 | Kernel TCP ACKs/retransmit active (0% loopback loss) |
| **UDP — Controlled Loss (10% configured drop, `seed=42`)** | 120 | 101 / 101 | 19 (15.83%) | 101 / 0 | 0.0 / 515.3 / 0.0 / 2626.0 / 5279.1 / 10270.9 | **None**: 19 datagrams permanently lost (proxy: `forwarded=101, dropped=19`) |
| **UDP — Controlled Loss + Reorder (10% drop, 20% delayed `15ms`, `seed=43`)** | 120 | 108 / 108 | 12 (10.00%) | 89 / 19 | 0.0 / 4770.8 / 90.1 / 21156.2 / 49551.6 / 58381.4 | **None**: 12 lost permanently; 19 arrived out of order (proxy: `forwarded=108, dropped=12, reordered=20`) |

- **Missing sequences in UDP 10% Drop run (`19` lost)**: `[2 12 15 19 23 38 48 51 57 66 69 78 79 86 92 94 112 117 120]`
- **Missing sequences in UDP 10% Drop + 20% Reorder run (`12` lost)**: `[6 8 21 23 32 54 59 61 73 85 101 102]`

> **Note on TCP under Controlled Kernel-Level Loss**: Kernel-level Layer-4 packet drop injection (such as `clumsy`/WinDivert on Windows or `tc netem` on Linux) requires Administrator/root privileges and a kernel packet-filter driver, neither of which is available in this non-elevated Windows environment (`Administrator: False`, no WinDivert/Npcap installed). A userspace Layer-7 proxy cannot simulate Layer-4 TCP segment loss because the proxy's OS kernel immediately `ACK`s incoming TCP segments before userspace reads them; dropping bytes in userspace would corrupt an already-ACKed byte stream rather than triggering TCP retransmissions. To run the standalone `tcp-receiver`/`tcp-sender` under real kernel-level 10% TCP segment loss on a machine with admin privileges, use `clumsy` (Windows) or `tc netem` (Linux):
>
> ```bash
> # Linux example: inject 10% packet loss on loopback, then run standalone TCP & UDP receivers/senders
> sudo tc qdisc add dev lo root netem loss 10%
> go run ./cmd/compare -mode tcp-receiver -listen 127.0.0.1:9002 -count 120
> go run ./cmd/compare -mode tcp-sender   -target 127.0.0.1:9002 -count 120
> sudo tc qdisc del dev lo root
> ```

### 4.2 What These Results Do and Do Not Prove

**What the results DO prove:**
1. **Loopback baselines hide UDP fragility**: On an unloaded loopback interface (`0%` loss), both UDP and TCP delivered `120/120` messages in order. Baseline testing alone cannot justify choosing UDP for chat.
2. **UDP provides zero recovery under packet loss**: When `StartUDPImpairmentProxy` dropped datagrams (`19/120` in the drop-only run; `12/120` in the drop+reorder run), UDP never detected or retransmitted the gaps, and the receiver's missing sequence numbers matched the proxy's `dropped` count (`19 == 19`, `12 == 12`).
3. **UDP passes network reordering straight to the application**: Delaying `20%` of datagrams by `15ms` caused `19` out-of-order deliveries (`in-order=89, out-of-order=19`) and increased mean latency from `~0.5ms–2.0ms` to `4.77ms`.
4. **TCP requires explicit framing and does not guarantee post-failure delivery**: Proven empirically by the framing (`120` messages coalesced into `26` reads) and abrupt-`RST` (`127` writes succeeded, `10` delivered, `117` lost) experiments detailed in Sections 5 and 6.

**What the results DO NOT prove:**
1. **Real WAN/Wi-Fi TCP congestion dynamics**: Because kernel-level TCP packet drop was not injected in this non-elevated sandbox and loopback has sub-millisecond RTT with no physical router queues, these runs do not measure TCP `cwnd` backoff, Fast Retransmit vs. RTO stalls, or head-of-line blocking under real internet loss.
2. **Sub-millisecond protocol overhead differences**: On Windows, monotonic tick granularity (~0.5–1ms) causes fast loopback transfers to record `0.0 µs` (`p50=0.0` in TCP baseline and UDP drop runs), while Go scheduler wakeups cause `p99` tail spikes (`23ms–49ms`) unrelated to wire transmission time.
3. **That UDP cannot be used for anything in chat**: They prove raw, unacknowledged UDP is unsuitable for reliable, ordered text chat—not that UDP is unsuitable for ephemeral signals (typing indicators, voice/video via WebRTC/SRTP, or custom reliable protocols like QUIC).

---

## 5. Why TCP Needs Application-Level Message Framing

TCP provides a **reliable, ordered, unstructured byte stream**—not a sequence of discrete messages. When an application calls `conn.Write(msgA)` and `conn.Write(msgB)`:

1. **Coalescing**: The OS kernel's TCP send buffer, Nagle's algorithm, and loopback/NIC buffering may pack `msgA` and `msgB` into a single TCP segment (or read buffer), so one `conn.Read()` returns multiple messages glued together.
2. **Splitting**: Conversely, if a message crosses an MSS/MTU boundary or a receiver's `Read()` buffer fills mid-message, one logical message is split across multiple `conn.Read()` calls.

### Empirical Framing Verification (`RunTCPFramingDemo`)

In `RunTCPFramingDemo` (`cmd/compare/tcp.go`), `120` newline-delimited JSON messages (`12,834` total bytes) were written back-to-back over TCP and read in `512`-byte raw `conn.Read()` chunks:

- **Messages sent**: `120`
- **Raw `Read()` calls**: `26` (far fewer than `120`, proving stream coalescing)
- **Coalesced reads (>1 `{` in a single `Read`)**: `25`
- **Split message boundary detected**: `true` (a JSON object straddled a `512`-byte read boundary)
- **Messages recovered after newline (`\n`) framing**: `120 / 120`

This is why real TCP protocols always add an **application-level framing layer**:
- `cmd/compare` uses **newline-delimited JSON** (`\n` + `bufio.Scanner`).
- `main.go` uses **RFC 6455 WebSocket framing** (`gorilla/websocket`), which encodes explicit opcode, masking key, and payload length headers on top of the TCP byte stream so `conn.ReadMessage()` always returns one complete chat message.

---

## 6. What TCP Cannot Guarantee After Connection Failure

TCP's reliability guarantee holds **only while the TCP connection remains alive**. Once a connection fails abruptly (process crash, `TCP RST`, network partition, or power loss), TCP **cannot guarantee** three critical properties:

1. **`Write()` success does not mean peer application delivery**: `conn.Write()` returns `nil` as soon as bytes are copied into the **local OS kernel's TCP send buffer**. Even an incoming TCP `ACK` only proves the **peer OS kernel** received the segment—not that the peer application called `Read()`, parsed the JSON, or wrote it to disk/screen (the classic End-to-End Argument).
2. **No post-failure delivery boundary notification**: When a connection breaks mid-stream, TCP returns an error (`ECONNRESET` / timeout) on subsequent I/O, but **cannot tell the sender** which exact application-level messages were already processed by the peer application versus discarded in kernel buffers or in-flight packets.
3. **No automatic cross-connection recovery or state persistence**: Reconnecting opens a brand-new TCP 4-tuple and sequence-number space (`ISN`). Any data dropped during the broken connection is permanently gone unless the application implements persistence, message IDs, and application-level acknowledgments/replay.

### Empirical Failure Verification (`RunTCPFailureDemo`)

In `RunTCPFailureDemo` (`cmd/compare/tcp.go`), the sender rapidly wrote numbered `256B+` messages over TCP while the receiver deliberately read `10` messages and then closed its socket with `SetLinger(0)` (emitting an immediate **TCP `RST`**):

- **Attempted messages**: `200`
- **Sender `Write()` calls returning `nil`**: `127`
- **Messages actually delivered to peer application**: `10`
- **Messages lost *after* `Write()` succeeded**: `117`
- **Subsequent sender error**: `write tcp 127.0.0.1:58759->127.0.0.1:58758: wsasend: An existing connection was forcibly closed by the remote host.`

In a chat application like `main.go`, this means if a user's Wi-Fi drops or a browser tab closes abruptly right after sending a message, the TCP stack cannot tell the client whether the server broadcast that message before the `RST`; reliable chat systems solve this above TCP with message IDs, server receipts (`ACK`), and history sync on reconnect.

---

## 7. Packet Capture Evidence & Verification Guide

### 7.1 Capture Environment Disclosure

In the current non-elevated Windows execution environment (`Administrator: False`), neither Wireshark/`tshark`/Npcap nor WinDivert is installed, and Windows `pktmon` could not initialize a capture session (`Error: Cannot obtain current state. The system cannot find the file specified.`). Consequently, **no live `.pcapng` packet capture file was recorded during this session**, and all empirical counts/latencies reported above come directly from the Go socket instrumentation in `cmd/compare`.

### 7.2 How to Capture and Verify Packet-Level Evidence Locally

To capture live loopback traffic for `main.go` (port `8080`) and `cmd/compare` (ports `9000–9002`) on Windows (with Administrator privileges or Wireshark + Npcap Loopback Adapter):

```powershell
# Option A: Built-in Windows pktmon (run in an elevated PowerShell)
pktmon filter add ChatTCP -p 8080
pktmon filter add CompareUDP -p 9001 -t UDP
pktmon filter add CompareTCP -p 9002 -t TCP
pktmon start --capture --pkt-size 0 -f chat_capture.etl
# ... run `go run .` or `go run ./cmd/compare -mode ...` ...
pktmon stop
pktmon etl2pcap chat_capture.etl -o chat_capture.pcapng
```

```bash
# Option B: tshark / Wireshark on the Npcap Loopback Adapter (Windows) or `lo` (Linux)
tshark -i "Adapter for loopback traffic capture" -f "tcp port 8080 or tcp port 9002 or udp port 9001" -w chat_capture.pcapng
```

### 7.3 How Packet Capture Evidence Supports Each Conclusion

When inspecting the resulting `.pcapng` trace in Wireshark, the following packet-level observations directly corroborate the conclusions in Sections 2–6:

1. **Connection Setup & WebSocket Upgrade (`tcp.port == 8080`)**:
   - The TCP trace starts with a 3-way handshake (`SYN`, `SYN, ACK`, `ACK`), followed by `GET /ws/{room}?username=...` and `HTTP/1.1 101 Switching Protocols`, and then WebSocket-framed payloads over that same 4-tuple.
   - By contrast, the UDP trace (`udp.port == 9001`) contains **no handshake packets**—the first packet on the wire is immediately datagram `seq=1`.
2. **Why TCP Needs Framing (`tcp.port == 9002 && tcp.len > 0`)**:
   - Dissecting the TCP payload of a single `PSH, ACK` segment during a burst shows multiple back-to-back `{"seq":...}\n` JSON objects concatenated inside one TCP segment (or one JSON object split across two consecutive `tcp.seq` segments). Meanwhile, each UDP frame (`udp.port == 9001`) has an 8-byte UDP header whose length field maps 1:1 to a single complete JSON message.
3. **Why UDP Fails Silently Under Loss/Reordering (`udp.port == 9001` behind `udp-proxy` on `9000`)**:
   - Filtering the receiver port (`udp.port == 9001`) shows missing sequence numbers in the JSON payloads (`seq=1` followed directly by `seq=3`) with **zero retransmitted UDP packets** and **zero ACKs** in the reverse direction.
   - Under kernel-level TCP loss (e.g., via `clumsy` or `tc netem` on `tcp.port == 9002`), Wireshark marks `TCP Dup ACK` frames followed by `TCP Fast Retransmission` / `TCP Retransmission` (`tcp.analysis.retransmission`)—explaining why TCP recovers lost segments at the cost of extra latency.
4. **What TCP Cannot Guarantee After Connection Failure (`tcp.flags.reset == 1`)**:
   - In the abrupt-failure scenario (`RunTCPFailureDemo`), Wireshark records `PSH, ACK` segments still in flight or buffered right as the peer emits `TCP RST` (`tcp.flags.reset == 1`). No `FIN` 4-way close occurs, and segments sent before the `RST` arrives are never delivered to the peer application despite earlier `Write()` calls returning `nil`.
