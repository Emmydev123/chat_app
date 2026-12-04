# CSC 423 — Multi-User Real-Time Chat Application (Go + WebSockets)

A simple, single-file Go real-time web chat server using `net/http` and `gorilla/websocket` over TCP.

> For the transport-layer explanation, **TCP vs. UDP Analysis (Questions 1–7)**, empirical comparison results, framing/failure analysis, and packet-capture guide, see [REPORT.md](./REPORT.md).

## Project Structure

```text
chat-go/
├── go.mod           # Go module (github.com/gorilla/websocket)
├── go.sum
├── main.go          # Complete server: HTTP static files, /health, /ws/{room} WebSockets
├── cmd/
│   └── compare/     # Separate UDP vs. TCP comparison tool (does not replace main.go)
│       ├── main.go
│       ├── protocol.go
│       ├── udp.go
│       ├── tcp.go
│       └── compare_test.go
├── public/
│   ├── index.html   # Basic web chat UI
│   ├── styles.css   # Clean UI styles
│   └── app.js       # Browser WebSocket client
├── README.md
└── REPORT.md        # Transport-layer explanation, Q1–Q7, & empirical UDP/TCP report
```

## Running the Application

```bash
cd chat-go
go run .
```

Then open **http://localhost:8080** in two or more browser tabs, enter different usernames, and chat in the same room (e.g. `general` or any custom room name).

### WebSocket Endpoint & JSON Format

- **Connect**: `ws://localhost:8080/ws/{room}?username=Alice`
- **Send (Client -> Server)**: `{ "content": "Hello!" }`
- **Receive (Server -> Client)**: `{ "sender": "Alice", "content": "Hello!", "msg_type": "chat", "timestamp": "10:55:00" }` (`msg_type` is `"chat"`, `"join"`, or `"leave"`).

## Running the Separate UDP vs. TCP Comparison Tool

```bash
# Run the full automated comparison benchmark (120 numbered messages per scenario)
go run ./cmd/compare -count 120

# Run unit & integration tests
go test -v ./...

# Or run standalone UDP receiver / impairment proxy / sender in separate terminals:
go run ./cmd/compare -mode udp-receiver -listen 127.0.0.1:9001 -count 100
go run ./cmd/compare -mode udp-proxy -listen 127.0.0.1:9000 -target 127.0.0.1:9001 -drop 0.10 -reorder 0.20
go run ./cmd/compare -mode udp-sender -target 127.0.0.1:9000 -count 100
```
