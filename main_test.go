package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func newTestChatServer() *httptest.Server {
	return httptest.NewServer(withCORS(newMux()))
}

func dialWS(t *testing.T, baseURL, room, username string) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(baseURL, "http") + "/ws/" + room + "?username=" + username
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws (%s): %v", username, err)
	}
	return conn
}

func readChatMsg(t *testing.T, conn *websocket.Conn) ChatMessage {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read ws message: %v", err)
	}
	var msg ChatMessage
	if err := json.Unmarshal(data, &msg); err != nil {
		t.Fatalf("unmarshal ChatMessage: %v (raw=%q)", err, string(data))
	}
	return msg
}

func resetRooms() {
	roomsMu.Lock()
	defer roomsMu.Unlock()
	rooms = make(map[string]map[*Client]bool)
}

func TestSimultaneousUsersAndRoomIsolation(t *testing.T) {
	resetRooms()
	srv := newTestChatServer()
	defer srv.Close()

	alice := dialWS(t, srv.URL, "general", "Alice")
	defer alice.Close()
	if msg := readChatMsg(t, alice); msg.MsgType != "join" || !strings.Contains(msg.Content, "Alice") {
		t.Fatalf("expected Alice join notice, got %+v", msg)
	}

	bob := dialWS(t, srv.URL, "general", "Bob")
	defer bob.Close()
	if msg := readChatMsg(t, alice); msg.MsgType != "join" || !strings.Contains(msg.Content, "Bob") {
		t.Fatalf("expected Alice to see Bob join, got %+v", msg)
	}
	if msg := readChatMsg(t, bob); msg.MsgType != "join" || !strings.Contains(msg.Content, "Bob") {
		t.Fatalf("expected Bob join notice, got %+v", msg)
	}

	charlie := dialWS(t, srv.URL, "random", "Charlie")
	defer charlie.Close()
	if msg := readChatMsg(t, charlie); msg.MsgType != "join" || !strings.Contains(msg.Content, "Charlie") {
		t.Fatalf("expected Charlie join notice in random, got %+v", msg)
	}

	if err := alice.WriteJSON(IncomingMessage{Content: "Hello Bob!"}); err != nil {
		t.Fatal(err)
	}
	if err := bob.WriteJSON(IncomingMessage{Content: "Hi Alice!"}); err != nil {
		t.Fatal(err)
	}

	for _, c := range []*websocket.Conn{alice, bob} {
		m1 := readChatMsg(t, c)
		m2 := readChatMsg(t, c)
		if m1.Sender != "Alice" || m1.Content != "Hello Bob!" || m2.Sender != "Bob" || m2.Content != "Hi Alice!" {
			t.Fatalf("unexpected message sequence: %+v, %+v", m1, m2)
		}
	}

	_ = charlie.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	if _, data, err := charlie.ReadMessage(); err == nil {
		t.Fatalf("expected room isolation for Charlie, got unexpected message: %s", string(data))
	}
}

func TestReconnectAndDisconnectBroadcast(t *testing.T) {
	resetRooms()
	srv := newTestChatServer()
	defer srv.Close()

	alice := dialWS(t, srv.URL, "general", "Alice")
	defer alice.Close()
	_ = readChatMsg(t, alice)

	bob := dialWS(t, srv.URL, "general", "Bob")
	_ = readChatMsg(t, alice)
	_ = readChatMsg(t, bob)

	_ = bob.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "bye"))
	_ = bob.Close()

	leaveMsg := readChatMsg(t, alice)
	if leaveMsg.MsgType != "leave" || !strings.Contains(leaveMsg.Content, "Bob") {
		t.Fatalf("expected Bob leave notice, got %+v", leaveMsg)
	}

	bob2 := dialWS(t, srv.URL, "general", "Bob")
	defer bob2.Close()
	rejoinAlice := readChatMsg(t, alice)
	rejoinBob := readChatMsg(t, bob2)
	if rejoinAlice.MsgType != "join" || rejoinBob.MsgType != "join" {
		t.Fatalf("expected rejoin notices, got %+v and %+v", rejoinAlice, rejoinBob)
	}

	if err := bob2.WriteJSON(IncomingMessage{Content: "I am back"}); err != nil {
		t.Fatal(err)
	}
	got := readChatMsg(t, alice)
	if got.Sender != "Bob" || got.Content != "I am back" {
		t.Fatalf("expected post-reconnect chat message, got %+v", got)
	}
}

func TestThreeSimultaneousClientsSameRoomWithReconnect(t *testing.T) {
	resetRooms()
	srv := newTestChatServer()
	defer srv.Close()

	alice := dialWS(t, srv.URL, "general", "Alice")
	defer alice.Close()
	_ = readChatMsg(t, alice)

	bob := dialWS(t, srv.URL, "general", "Bob")
	defer bob.Close()
	_ = readChatMsg(t, alice)
	_ = readChatMsg(t, bob)

	charlie := dialWS(t, srv.URL, "general", "Charlie")
	_ = readChatMsg(t, alice)
	_ = readChatMsg(t, bob)
	_ = readChatMsg(t, charlie)

	_ = charlie.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "bye"))
	_ = charlie.Close()

	if m := readChatMsg(t, alice); m.MsgType != "leave" || !strings.Contains(m.Content, "Charlie") {
		t.Fatalf("expected Alice to see Charlie leave, got %+v", m)
	}
	if m := readChatMsg(t, bob); m.MsgType != "leave" || !strings.Contains(m.Content, "Charlie") {
		t.Fatalf("expected Bob to see Charlie leave, got %+v", m)
	}

	charlie2 := dialWS(t, srv.URL, "general", "Charlie")
	defer charlie2.Close()
	_ = readChatMsg(t, alice)
	_ = readChatMsg(t, bob)
	_ = readChatMsg(t, charlie2)

	if err := charlie2.WriteJSON(IncomingMessage{Content: "Rejoined all three!"}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*websocket.Conn{alice, bob, charlie2} {
		got := readChatMsg(t, c)
		if got.Sender != "Charlie" || got.Content != "Rejoined all three!" {
			t.Fatalf("expected all 3 clients to receive post-reconnect message, got %+v", got)
		}
	}
}

func TestMalformedAndWhitespaceInputIgnoredGracefully(t *testing.T) {
	resetRooms()
	srv := newTestChatServer()
	defer srv.Close()

	alice := dialWS(t, srv.URL, "general", "Alice")
	defer alice.Close()
	_ = readChatMsg(t, alice)

	if err := alice.WriteMessage(websocket.TextMessage, []byte("{not-valid-json")); err != nil {
		t.Fatal(err)
	}
	if err := alice.WriteMessage(websocket.BinaryMessage, []byte{0x01, 0x02, 0x03}); err != nil {
		t.Fatal(err)
	}
	if err := alice.WriteJSON(IncomingMessage{Content: "    "}); err != nil {
		t.Fatal(err)
	}

	if err := alice.WriteJSON(IncomingMessage{Content: "Valid after bad inputs"}); err != nil {
		t.Fatal(err)
	}
	got := readChatMsg(t, alice)
	if got.Sender != "Alice" || got.Content != "Valid after bad inputs" {
		t.Fatalf("expected only valid message after malformed inputs, got %+v", got)
	}
}

func TestWebSocketHealthAndBurstDelivery(t *testing.T) {
	resetRooms()
	srv := newTestChatServer()
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK from /health, got %d", resp.StatusCode)
	}

	alice := dialWS(t, srv.URL, "burst", "Alice")
	defer alice.Close()
	_ = readChatMsg(t, alice)

	const burstCount = 50
	for i := 1; i <= burstCount; i++ {
		if err := alice.WriteJSON(IncomingMessage{Content: "burst"}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i <= burstCount; i++ {
		msg := readChatMsg(t, alice)
		if msg.MsgType != "chat" || msg.Content != "burst" {
			t.Fatalf("burst message %d mismatch: %+v", i, msg)
		}
	}
}

func TestTestRoute(t *testing.T) {
	srv := newTestChatServer()
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/test")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK from /test, got %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "hello world" {
		t.Fatalf("expected %q, got %q", "hello world", string(body))
	}
}

