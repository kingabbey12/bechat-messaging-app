package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// Message represents the WS protocol payload
// {"type":"join","room":"general","userId":"u1"}
// {"type":"message","room":"general","userId":"u1","text":"hello"}

type Message struct {
	Type   string `json:"type"`
	Room   string `json:"room"`
	UserID string `json:"userId"`
	Text   string `json:"text,omitempty"`
}

type Client struct {
	conn   *websocket.Conn
	room   string
	userID string
}

type Hub struct {
	mu     sync.RWMutex
	rooms  map[string]map[*Client]struct{}
}

func newHub() *Hub { return &Hub{rooms: make(map[string]map[*Client]struct{})} }

func (h *Hub) join(room string, c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.rooms[room]; !ok {
		h.rooms[room] = make(map[*Client]struct{})
	}
	h.rooms[room][c] = struct{}{}
}

func (h *Hub) leave(room string, c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if m, ok := h.rooms[room]; ok {
		delete(m, c)
		if len(m) == 0 { delete(h.rooms, room) }
	}
}

func (h *Hub) broadcast(room string, msg Message, except *Client) {
	h.mu.RLock()
	clients := h.rooms[room]
	h.mu.RUnlock()
	if len(clients) == 0 { return }
	payload, _ := json.Marshal(struct{
		Type   string `json:"type"`
		Room   string `json:"room"`
		UserID string `json:"userId"`
		Text   string `json:"text"`
		Ts     int64  `json:"ts"`
	}{Type: "message", Room: room, UserID: msg.UserID, Text: msg.Text, Ts: time.Now().UnixMilli()})
	for c := range clients {
		if c == except { continue }
		c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := c.conn.WriteMessage(websocket.TextMessage, payload); err != nil {
			log.Println("write error:", err)
		}
	}
}

var upgrader = websocket.Upgrader{ CheckOrigin: func(r *http.Request) bool { return true } }

var hub = newHub()

func wsHandler(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil { log.Println("upgrade error:", err); return }
	client := &Client{conn: conn}

	defer func() {
		if client.room != "" { hub.leave(client.room, client) }
		_ = conn.Close()
	}()

	conn.SetReadLimit(1 << 20)
	_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})

	go func() {
		for {
			time.Sleep(30 * time.Second)
			deadline := time.Now().Add(5 * time.Second)
			if err := conn.WriteControl(websocket.PingMessage, []byte("ping"), deadline); err != nil { return }
		}
	}()

	for {
		_, data, err := conn.ReadMessage()
		if err != nil { break }
		var msg Message
		if err := json.Unmarshal(data, &msg); err != nil { continue }
		switch msg.Type {
		case "join":
			if msg.Room == "" { msg.Room = "general" }
			client.room = msg.Room
			client.userID = msg.UserID
			hub.join(client.room, client)
			ack, _ := json.Marshal(struct{ Type, Room string }{Type: "joined", Room: client.room})
			_ = conn.WriteMessage(websocket.TextMessage, ack)
		case "message":
			if client.room == "" { continue }
			hub.broadcast(client.room, msg, client)
		default:
			// ignore
		}
	}
}

func main() {
	port := getEnv("WS_PORT", "8090")
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", wsHandler)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200); _, _ = w.Write([]byte("ok")) })

	srv := &http.Server{ Addr: ":" + port, Handler: mux, ReadTimeout: 5*time.Second, WriteTimeout: 10*time.Second, IdleTimeout: 60*time.Second }
	log.Printf("ws listening on :%s", port)
	log.Fatal(srv.ListenAndServe())
}

func getEnv(key, def string) string { if v := os.Getenv(key); v != "" { return v }; return def }
