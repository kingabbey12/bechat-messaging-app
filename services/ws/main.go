package main

import (
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	_ "github.com/mattn/go-sqlite3"
)

// Message represents the WS protocol payload
// {"type":"join","room":"general","userId":"u1"}
// {"type":"message","room":"general","userId":"u1","text":"hello"}

type Message struct {
	Type     string `json:"type"`
	Room     string `json:"room"`
	UserID   string `json:"userId"`
	Text     string `json:"text,omitempty"`
	ClientID string `json:"clientId,omitempty"`
	Kind     string `json:"kind,omitempty"`
	URL      string `json:"url,omitempty"`
	Caption  string `json:"caption,omitempty"`
}

type Client struct {
	conn   *websocket.Conn
	room   string
	userID string
}

type Hub struct {
	mu    sync.RWMutex
	rooms map[string]map[*Client]struct{}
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
		if len(m) == 0 {
			delete(h.rooms, room)
		}
	}
}

func (h *Hub) broadcast(room string, msg Message, except *Client, serverID int64) {
	h.mu.RLock()
	clients := h.rooms[room]
	h.mu.RUnlock()
	if len(clients) == 0 {
		return
	}
	payload, _ := json.Marshal(struct {
		Type    string `json:"type"`
		Room    string `json:"room"`
		UserID  string `json:"userId"`
		Text    string `json:"text"`
		Kind    string `json:"kind,omitempty"`
		URL     string `json:"url,omitempty"`
		Caption string `json:"caption,omitempty"`
		Ts      int64  `json:"ts"`
		ID      int64  `json:"id"`
	}{Type: "message", Room: room, UserID: msg.UserID, Text: msg.Text, Kind: msg.Kind, URL: msg.URL, Caption: msg.Caption, Ts: time.Now().UnixMilli(), ID: serverID})
	for c := range clients {
		if c == except {
			continue
		}
		c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := c.conn.WriteMessage(websocket.TextMessage, payload); err != nil {
			log.Println("write error:", err)
		}
	}
}

var upgrader = websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}

var hub = newHub()
var db *sql.DB

func wsHandler(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Println("upgrade error:", err)
		return
	}
	client := &Client{conn: conn}

	defer func() {
		if client.room != "" {
			// broadcast presence offline
			hub.mu.RLock()
			peers := hub.rooms[client.room]
			hub.mu.RUnlock()
			note := struct {
				Type   string `json:"type"`
				Room   string `json:"room"`
				UserID string `json:"userId"`
				Active bool   `json:"active"`
			}{Type: "presence", Room: client.room, UserID: client.userID, Active: false}
			pkt, _ := json.Marshal(note)
			for c := range peers {
				if c == client {
					continue
				}
				_ = c.conn.WriteMessage(websocket.TextMessage, pkt)
			}
			hub.leave(client.room, client)
		}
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
			if err := conn.WriteControl(websocket.PingMessage, []byte("ping"), deadline); err != nil {
				return
			}
		}
	}()

	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			break
		}
		var msg Message
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		switch msg.Type {
		case "join":
			if msg.Room == "" {
				msg.Room = "general"
			}
			client.room = msg.Room
			client.userID = msg.UserID
			hub.join(client.room, client)
			ack, _ := json.Marshal(struct{ Type, Room string }{Type: "joined", Room: client.room})
			_ = conn.WriteMessage(websocket.TextMessage, ack)
			// broadcast presence online
			hub.mu.RLock()
			peers := hub.rooms[client.room]
			hub.mu.RUnlock()
			pres := struct {
				Type   string `json:"type"`
				Room   string `json:"room"`
				UserID string `json:"userId"`
				Active bool   `json:"active"`
			}{Type: "presence", Room: client.room, UserID: client.userID, Active: true}
			pkt, _ := json.Marshal(pres)
			for c := range peers {
				if c == client {
					continue
				}
				_ = c.conn.WriteMessage(websocket.TextMessage, pkt)
			}
			// Send recent history (last 50). Try extended columns first; fallback to legacy
			if rows, err := db.Query("SELECT user_id, text, kind, url, caption, ts FROM messages WHERE room = ? ORDER BY ts DESC LIMIT 50", client.room); err == nil {
				defer rows.Close()
				type hist struct {
					Type, Room, UserID, Text, Kind, URL, Caption string
					Ts                                           int64
				}
				var items []hist
				for rows.Next() {
					var u, t, k, url, cap string
					var ts int64
					_ = rows.Scan(&u, &t, &k, &url, &cap, &ts)
					items = append(items, hist{Type: "message", Room: client.room, UserID: u, Text: t, Kind: k, URL: url, Caption: cap, Ts: ts})
				}
				for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
					items[i], items[j] = items[j], items[i]
				}
				for _, it := range items {
					buf, _ := json.Marshal(it)
					_ = conn.WriteMessage(websocket.TextMessage, buf)
				}
			} else if rows2, err2 := db.Query("SELECT user_id, text, ts FROM messages WHERE room = ? ORDER BY ts DESC LIMIT 50", client.room); err2 == nil {
				defer rows2.Close()
				type hist2 struct {
					Type, Room, UserID, Text string
					Ts                       int64
				}
				var items2 []hist2
				for rows2.Next() {
					var u, t string
					var ts int64
					_ = rows2.Scan(&u, &t, &ts)
					items2 = append(items2, hist2{Type: "message", Room: client.room, UserID: u, Text: t, Ts: ts})
				}
				for i, j := 0, len(items2)-1; i < j; i, j = i+1, j-1 {
					items2[i], items2[j] = items2[j], items2[i]
				}
				for _, it := range items2 {
					buf, _ := json.Marshal(it)
					_ = conn.WriteMessage(websocket.TextMessage, buf)
				}
			}
		case "message":
			if client.room == "" {
				continue
			}
			// persist; try extended schema and fallback to legacy
			if msg.Kind == "" {
				msg.Kind = "text"
			}
			if msg.Kind == "image" && msg.Text == "" {
				if msg.Caption != "" {
					msg.Text = "[image] " + msg.URL + " | " + msg.Caption
				} else {
					msg.Text = "[image] " + msg.URL
				}
			}
			res, err := db.Exec("INSERT INTO messages(room, user_id, text, kind, url, caption, ts) VALUES(?,?,?,?,?,?,?)", client.room, msg.UserID, msg.Text, msg.Kind, msg.URL, msg.Caption, time.Now().UnixMilli())
			if err != nil {
				res, err = db.Exec("INSERT INTO messages(room, user_id, text, ts) VALUES(?,?,?,?)", client.room, msg.UserID, msg.Text, time.Now().UnixMilli())
				if err != nil {
					log.Println("sqlite insert error:", err)
				}
			}
			var serverID int64
			if res != nil {
				serverID, _ = res.LastInsertId()
			}
			// ack back to sender
			ack := struct {
				Type     string `json:"type"`
				Room     string `json:"room"`
				ClientID string `json:"clientId,omitempty"`
				ServerID int64  `json:"serverId,omitempty"`
				Ts       int64  `json:"ts"`
			}{Type: "ack", Room: client.room, ClientID: msg.ClientID, ServerID: serverID, Ts: time.Now().UnixMilli()}
			buf, _ := json.Marshal(ack)
			_ = conn.WriteMessage(websocket.TextMessage, buf)
			hub.broadcast(client.room, msg, client, serverID)
		case "typing":
			if client.room == "" {
				continue
			}
			// forward typing to others (not persisted)
			note := struct {
				Type   string `json:"type"`
				Room   string `json:"room"`
				UserID string `json:"userId"`
				Active bool   `json:"active"`
			}{Type: "typing", Room: client.room, UserID: client.userID, Active: true}
			hub.mu.RLock()
			peers := hub.rooms[client.room]
			hub.mu.RUnlock()
			pkt, _ := json.Marshal(note)
			for c := range peers {
				if c == client {
					continue
				}
				_ = c.conn.WriteMessage(websocket.TextMessage, pkt)
			}
		case "reaction":
			if client.room == "" {
				continue
			}
			var raw map[string]interface{}
			_ = json.Unmarshal(data, &raw)
			emoji, _ := raw["emoji"].(string)
			var msgID int64
			if v, ok := raw["msgId"]; ok {
				switch t := v.(type) {
				case float64:
					msgID = int64(t)
				case int64:
					msgID = t
				}
			}
			note := struct {
				Type   string `json:"type"`
				Room   string `json:"room"`
				UserID string `json:"userId"`
				MsgID  int64  `json:"msgId"`
				Emoji  string `json:"emoji"`
			}{Type: "reaction", Room: client.room, UserID: client.userID, MsgID: msgID, Emoji: emoji}
			hub.mu.RLock()
			peers := hub.rooms[client.room]
			hub.mu.RUnlock()
			pkt, _ := json.Marshal(note)
			for c := range peers {
				if c == client {
					continue
				}
				_ = c.conn.WriteMessage(websocket.TextMessage, pkt)
			}
		case "delete":
			if client.room == "" {
				continue
			}
			var raw map[string]interface{}
			_ = json.Unmarshal(data, &raw)
			var msgID int64
			if v, ok := raw["msgId"]; ok {
				switch t := v.(type) {
				case float64:
					msgID = int64(t)
				case int64:
					msgID = t
				}
			}
			note := struct {
				Type   string `json:"type"`
				Room   string `json:"room"`
				UserID string `json:"userId"`
				MsgID  int64  `json:"msgId"`
			}{Type: "delete", Room: client.room, UserID: client.userID, MsgID: msgID}
			hub.mu.RLock()
			peers := hub.rooms[client.room]
			hub.mu.RUnlock()
			pkt, _ := json.Marshal(note)
			for c := range peers {
				if c == client {
					continue
				}
				_ = c.conn.WriteMessage(websocket.TextMessage, pkt)
			}
		case "edit":
			if client.room == "" {
				continue
			}
			var raw map[string]interface{}
			_ = json.Unmarshal(data, &raw)
			newText, _ := raw["text"].(string)
			var msgID int64
			if v, ok := raw["msgId"]; ok {
				switch t := v.(type) {
				case float64:
					msgID = int64(t)
				case int64:
					msgID = t
				}
			}
			note := struct {
				Type   string `json:"type"`
				Room   string `json:"room"`
				UserID string `json:"userId"`
				MsgID  int64  `json:"msgId"`
				Text   string `json:"text"`
			}{Type: "edit", Room: client.room, UserID: client.userID, MsgID: msgID, Text: newText}
			hub.mu.RLock()
			peers := hub.rooms[client.room]
			hub.mu.RUnlock()
			pkt, _ := json.Marshal(note)
			for c := range peers {
				if c == client {
					continue
				}
				_ = c.conn.WriteMessage(websocket.TextMessage, pkt)
			}
		case "read":
			if client.room == "" {
				continue
			}
			// notify others that this user has read up to now (not persisted)
			note := struct {
				Type   string `json:"type"`
				Room   string `json:"room"`
				UserID string `json:"userId"`
				Ts     int64  `json:"ts"`
			}{Type: "read", Room: client.room, UserID: client.userID, Ts: time.Now().UnixMilli()}
			hub.mu.RLock()
			peers := hub.rooms[client.room]
			hub.mu.RUnlock()
			pkt, _ := json.Marshal(note)
			for c := range peers {
				if c == client {
					continue
				}
				_ = c.conn.WriteMessage(websocket.TextMessage, pkt)
			}
		default:
			// ignore
		}
	}
}

func main() {
	port := getEnv("WS_PORT", "8090")
	var err error
	db, err = sql.Open("sqlite3", "./ws_messages.db")
	if err != nil {
		log.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS messages (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        room TEXT NOT NULL,
        user_id TEXT NOT NULL,
        text TEXT NOT NULL,
        ts INTEGER NOT NULL
	); CREATE INDEX IF NOT EXISTS idx_messages_room_ts ON messages(room, ts DESC);`); err != nil {
		log.Fatal(err)
	}
	// Add extended columns if they do not exist (ignore errors)
	_, _ = db.Exec("ALTER TABLE messages ADD COLUMN kind TEXT")
	_, _ = db.Exec("ALTER TABLE messages ADD COLUMN url TEXT")
	_, _ = db.Exec("ALTER TABLE messages ADD COLUMN caption TEXT")
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", wsHandler)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200); _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("/history", func(w http.ResponseWriter, r *http.Request) {
		room := r.URL.Query().Get("room")
		if room == "" {
			w.WriteHeader(400)
			_, _ = w.Write([]byte("room required"))
			return
		}
		type item struct {
			ID      int64  `json:"id"`
			UserID  string `json:"userId"`
			Text    string `json:"text"`
			Kind    string `json:"kind"`
			URL     string `json:"url"`
			Caption string `json:"caption"`
			Ts      int64  `json:"ts"`
		}
		out := make([]item, 0)
		if rows, err := db.Query("SELECT id, user_id, text, kind, url, caption, ts FROM messages WHERE room = ? ORDER BY ts DESC LIMIT 100", room); err == nil {
			defer rows.Close()
			for rows.Next() {
				var it item
				_ = rows.Scan(&it.ID, &it.UserID, &it.Text, &it.Kind, &it.URL, &it.Caption, &it.Ts)
				out = append(out, it)
			}
		} else if rows2, err2 := db.Query("SELECT id, user_id, text, ts FROM messages WHERE room = ? ORDER BY ts DESC LIMIT 100", room); err2 == nil {
			defer rows2.Close()
			for rows2.Next() {
				var it item
				_ = rows2.Scan(&it.ID, &it.UserID, &it.Text, &it.Ts)
				out = append(out, it)
			}
		} else {
			w.WriteHeader(500)
			_, _ = w.Write([]byte("db error"))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})

	srv := &http.Server{Addr: ":" + port, Handler: mux, ReadTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	log.Printf("ws listening on :%s", port)
	log.Fatal(srv.ListenAndServe())
}

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
