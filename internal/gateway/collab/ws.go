package collab

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	writeWait      = 10 * time.Second
	pongWait       = 60 * time.Second
	pingPeriod     = (pongWait * 9) / 10
	readBufferSize = 4096
)

type outboundMessage struct {
	messageType int
	data        []byte
}

// Client is one authenticated WebSocket participant in a room.
type Client struct {
	id        string
	hub       *Hub
	room      *Room
	actor     Actor
	access    Access
	conn      *websocket.Conn
	out       chan outboundMessage
	done      chan struct{}
	closeOnce sync.Once
}

func (c *Client) close() {
	if c == nil {
		return
	}
	c.closeOnce.Do(func() {
		close(c.done)
		if c.conn != nil {
			_ = c.conn.Close()
		}
	})
}

func (c *Client) writeLoop() {
	ticker := time.NewTicker(pingPeriod)
	defer ticker.Stop()
	for {
		select {
		case <-c.done:
			return
		case msg := <-c.out:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(msg.messageType, msg.data); err != nil {
				c.close()
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				c.close()
				return
			}
		}
	}
}

func sameHostOrigin(req *http.Request) bool {
	origin := strings.TrimSpace(req.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	host := req.Host
	return strings.HasSuffix(origin, "://"+host) || origin == host
}

// ServeWS authenticates, authorizes and upgrades one Collab Room WebSocket.
func (h *Hub) ServeWS(w http.ResponseWriter, req *http.Request) {
	if h == nil {
		http.Error(w, "collab hub unavailable", http.StatusServiceUnavailable)
		return
	}
	documentID := strings.TrimSpace(req.PathValue("documentID"))
	if documentID == "" {
		documentID = strings.TrimSpace(req.URL.Query().Get("documentId"))
	}
	if documentID == "" {
		http.Error(w, "document id is required", http.StatusBadRequest)
		return
	}
	if h.opts.authenticate == nil {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	actor, err := h.opts.authenticate(req.Context(), req)
	if err != nil || strings.TrimSpace(actor.UserID) == "" {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	if h.opts.authorize == nil {
		http.Error(w, "room access denied", http.StatusForbidden)
		return
	}
	access, err := h.opts.authorize.Authorize(req.Context(), actor, documentID)
	if err != nil {
		http.Error(w, "room authorization failed", http.StatusForbidden)
		return
	}
	if access != AccessEdit && access != AccessView {
		http.Error(w, "room access denied", http.StatusForbidden)
		return
	}
	h.mu.RLock()
	if h.closed {
		h.mu.RUnlock()
		http.Error(w, "collab hub closed", http.StatusServiceUnavailable)
		return
	}
	h.mu.RUnlock()

	upgrader := websocket.Upgrader{
		ReadBufferSize:  readBufferSize,
		WriteBufferSize: readBufferSize,
		CheckOrigin:     sameHostOrigin,
	}
	conn, err := upgrader.Upgrade(w, req, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(h.opts.maxFrameBytes)
	_ = conn.SetReadDeadline(time.Now().Add(pongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(pongWait))
	})

	client := &Client{
		id:     h.nextClientID(),
		hub:    h,
		actor:  actor,
		access: access,
		conn:   conn,
		out:    make(chan outboundMessage, h.opts.sendQueue),
		done:   make(chan struct{}),
	}
	room, err := h.joinRoom(documentID, client)
	if err != nil {
		client.close()
		return
	}
	client.room = room
	defer h.wg.Done()

	var handlerWG sync.WaitGroup
	handlerWG.Add(1)
	go func() {
		defer handlerWG.Done()
		client.writeLoop()
	}()

	welcome := room.welcomePayload(client)
	select {
	case client.out <- outboundMessage{messageType: websocket.TextMessage, data: welcome}:
	default:
	}
	room.mu.Lock()
	slow := room.broadcastPresenceLocked(client)
	room.mu.Unlock()
	for _, c := range slow {
		c.close()
	}

	defer func() {
		h.leaveRoom(room, client)
		client.close()
		handlerWG.Wait()
	}()

	for {
		messageType, payload, readErr := conn.ReadMessage()
		if readErr != nil {
			return
		}
		_ = conn.SetReadDeadline(time.Now().Add(pongWait))
		switch messageType {
		case websocket.BinaryMessage:
			if len(payload) < 2 || payload[0] != FrameVersion || payload[1] != FrameUpdate {
				room.sendError(client, "invalid_frame", "expected version 1 update frame")
				continue
			}
			if err := room.applyUpdate(req.Context(), client, payload[2:]); err != nil {
				// applyUpdate already sent a structured error frame.
				continue
			}
		case websocket.TextMessage:
			var envelope struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal(payload, &envelope); err != nil {
				room.sendError(client, "invalid_json", "invalid JSON message")
				continue
			}
			switch envelope.Type {
			case "awareness":
				if err := room.handleAwareness(req.Context(), client, payload); err != nil {
					room.sendError(client, "invalid_awareness", "invalid awareness payload")
				}
			case "ping":
				response, _ := json.Marshal(map[string]any{"type": "pong"})
				select {
				case client.out <- outboundMessage{messageType: websocket.TextMessage, data: response}:
				default:
				}
			default:
				room.sendError(client, "unsupported_type", "unsupported message type")
			}
		}
	}
}

// RegisterRoutes mounts the Collab Room WS and online-room listing routes.
func (h *Hub) RegisterRoutes(mux *http.ServeMux) {
	if mux == nil || h == nil {
		return
	}
	mux.HandleFunc("GET /api/collab/ws/{documentID}", h.ServeWS)
	mux.HandleFunc("GET /ws/collab/{documentID}", h.ServeWS)
	mux.HandleFunc("GET /api/collab/rooms", h.handleRooms)
}

func (h *Hub) handleRooms(w http.ResponseWriter, req *http.Request) {
	if h.opts.authenticate == nil {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	if _, err := h.opts.authenticate(req.Context(), req); err != nil {
		http.Error(w, "authentication required", http.StatusUnauthorized)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"rooms": h.Rooms()})
}

var _ = context.Background
