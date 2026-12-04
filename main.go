package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// The JSON message we send to connected browsers
type ChatMessage struct {
	Sender    string `json:"sender"`
	Content   string `json:"content"`
	MsgType   string `json:"msg_type"` // "chat", "join", or "leave"
	Timestamp string `json:"timestamp"`
}

// The JSON message we receive from a browser
type IncomingMessage struct {
	Content string `json:"content"`
}

// Represents one connected user's WebSocket and outgoing message queue
type Client struct {
	conn *websocket.Conn
	send chan []byte
}

// Shared state holding all chat rooms:
// room_name -> set of connected clients in that room
var (
	roomsMu sync.Mutex
	rooms   = make(map[string]map[*Client]bool)
)

// Upgrades an HTTP connection (over TCP) to a WebSocket connection
var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		return true // Allow connections from any origin (CORS)
	},
}

// Helper: get the current UTC time as "HH:MM:SS"
func currentTime() string {
	return time.Now().UTC().Format("15:04:05")
}

// Helper: build a ChatMessage and turn it into JSON bytes
func makeJSONMessage(sender, content, msgType string) []byte {
	msg := ChatMessage{
		Sender:    sender,
		Content:   content,
		MsgType:   msgType,
		Timestamp: currentTime(),
	}
	data, _ := json.Marshal(msg)
	return data
}

// Helper: send a JSON message to every client currently in a room
func broadcast(room string, data []byte) {
	roomsMu.Lock()
	defer roomsMu.Unlock()

	for client := range rooms[room] {
		select {
		case client.send <- data:
		default:
			// Drop if client's send buffer is full
		}
	}
}

func newMux() *http.ServeMux {
	mux := http.NewServeMux()

	// Set up our routes (same structure as the Rust server)
	mux.HandleFunc("GET /ws/{room}", wsHandler)
	mux.HandleFunc("GET /health", healthCheck)
	mux.HandleFunc("GET /test", testHandler)
	mux.Handle("/", http.FileServer(http.Dir("public")))

	return mux
}

func main() {
	mux := newMux()

	// Read PORT from environment, or default to 8080
	port := os.Getenv("PORT")
	if port == "" {
		port = "9090"
	}

	addr := "0.0.0.0:" + port
	log.Printf("Server running on http://localhost:%s", port)

	// ListenAndServe opens a TCP listener on addr and serves HTTP + WebSockets
	if err := http.ListenAndServe(addr, withCORS(mux)); err != nil {
		log.Fatal(err)
	}
}

// Simple CORS middleware (allows a separate frontend dev server to connect)
func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "*")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func healthCheck(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte("OK"))
}

func testHandler(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte("hello world"))
}

// Called when a user connects to /ws/{room}?username=...
func wsHandler(w http.ResponseWriter, r *http.Request) {
	room := r.PathValue("room")
	if room == "" {
		room = "general"
	}

	// Clean up the username, or use "Anonymous" if none was given
	username := strings.TrimSpace(r.URL.Query().Get("username"))
	if username == "" {
		username = "Anonymous"
	}

	// Upgrade the HTTP connection to a WebSocket connection over the same TCP socket
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("WebSocket upgrade failed: %v", err)
		return
	}

	handleSocket(conn, room, username)
}

// Runs for the lifetime of a single user's WebSocket connection
func handleSocket(conn *websocket.Conn, room, username string) {
	log.Printf("%s joined room '%s'", username, room)

	client := &Client{
		conn: conn,
		send: make(chan []byte, 100),
	}

	// 1. Add this client to the room (create the room map if it doesn't exist yet)
	roomsMu.Lock()
	if rooms[room] == nil {
		rooms[room] = make(map[*Client]bool)
	}
	rooms[room][client] = true
	roomsMu.Unlock()

	// 2. Tell everyone in the room that this user joined
	joinMsg := makeJSONMessage("System", fmt.Sprintf("%s joined the room", username), "join")
	broadcast(room, joinMsg)

	// 3. Background goroutine: send queued room messages to this user's browser
	go func() {
		for data := range client.send {
			if err := conn.WriteMessage(websocket.TextMessage, data); err != nil {
				break
			}
		}
		_ = conn.Close()
	}()

	// 4. Main loop: listen to this user's browser and broadcast their messages to the room
	for {
		msgType, payload, err := conn.ReadMessage()
		if err != nil {
			// User disconnected (closed tab, network drop, or Close frame)
			break
		}

		if msgType == websocket.TextMessage {
			var incoming IncomingMessage
			if err := json.Unmarshal(payload, &incoming); err == nil {
				content := strings.TrimSpace(incoming.Content)
				if content != "" {
					chatMsg := makeJSONMessage(username, content, "chat")
					broadcast(room, chatMsg)
				}
			}
		}
	}

	// 5. Remove this client from the room and stop the background sending goroutine
	roomsMu.Lock()
	delete(rooms[room], client)
	if len(rooms[room]) == 0 {
		delete(rooms, room)
	}
	roomsMu.Unlock()

	close(client.send)
	_ = conn.Close()

	// 6. Tell everyone in the room that this user left
	log.Printf("%s left room '%s'", username, room)
	leaveMsg := makeJSONMessage("System", fmt.Sprintf("%s left the room", username), "leave")
	broadcast(room, leaveMsg)
}
