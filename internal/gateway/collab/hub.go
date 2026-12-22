package collab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	defaultPersistInterval = 5 * time.Second
	defaultSendQueue       = 64
	defaultMaxFrameBytes   = 1 << 20
)

type hubOptions struct {
	merger          Merger
	persister       Persister
	authenticate    Authenticator
	authorize       Authorizer
	logger          *slog.Logger
	now             func() time.Time
	persistInterval time.Duration
	sendQueue       int
	maxFrameBytes   int64
}

// HubOption customizes a Hub.
type HubOption func(*hubOptions)

// WithMerger sets the lobe-collab gRPC merger port.
func WithMerger(merger Merger) HubOption {
	return func(o *hubOptions) { o.merger = merger }
}

// WithPersister sets the periodic snapshot persistence port.
func WithPersister(persister Persister) HubOption {
	return func(o *hubOptions) { o.persister = persister }
}

// WithAuthenticator sets the WS upgrade authenticator.
func WithAuthenticator(authenticate Authenticator) HubOption {
	return func(o *hubOptions) { o.authenticate = authenticate }
}

// WithAuthorizer sets the document room authorizer.
func WithAuthorizer(authorize Authorizer) HubOption {
	return func(o *hubOptions) { o.authorize = authorize }
}

// WithLogger sets the structured logger.
func WithLogger(logger *slog.Logger) HubOption {
	return func(o *hubOptions) {
		if logger != nil {
			o.logger = logger
		}
	}
}

// WithClock injects the clock.
func WithClock(now func() time.Time) HubOption {
	return func(o *hubOptions) {
		if now != nil {
			o.now = now
		}
	}
}

// WithPersistInterval sets the room snapshot persistence cadence.
func WithPersistInterval(interval time.Duration) HubOption {
	return func(o *hubOptions) {
		if interval > 0 {
			o.persistInterval = interval
		}
	}
}

// WithSendQueue sets each client's outbound queue size.
func WithSendQueue(size int) HubOption {
	return func(o *hubOptions) {
		if size > 0 {
			o.sendQueue = size
		}
	}
}

// WithMaxFrameBytes sets the maximum accepted WS frame size.
func WithMaxFrameBytes(size int64) HubOption {
	return func(o *hubOptions) {
		if size > 0 {
			o.maxFrameBytes = size
		}
	}
}

// Hub owns all online collab rooms and coordinates awareness/persistence.
type Hub struct {
	mu        sync.RWMutex
	rooms     map[string]*Room
	closed    bool
	opts      hubOptions
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	clientSeq uint64
}

// NewHub builds a collab room hub. The persistence ticker starts immediately
// when a Persister is configured.
func NewHub(opts ...HubOption) *Hub {
	resolved := hubOptions{
		logger:          slog.Default(),
		now:             time.Now,
		persistInterval: defaultPersistInterval,
		sendQueue:       defaultSendQueue,
		maxFrameBytes:   defaultMaxFrameBytes,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&resolved)
		}
	}
	if resolved.logger == nil {
		resolved.logger = slog.Default()
	}
	ctx, cancel := context.WithCancel(context.Background())
	h := &Hub{
		rooms:  make(map[string]*Room),
		opts:   resolved,
		cancel: cancel,
	}
	if resolved.persister != nil {
		h.wg.Add(1)
		go h.persistLoop(ctx)
	}
	return h
}

func (h *Hub) persistLoop(ctx context.Context) {
	defer h.wg.Done()
	ticker := time.NewTicker(h.opts.persistInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := h.PersistDirty(ctx); err != nil && !errors.Is(err, context.Canceled) {
				h.opts.logger.Warn("collab room persistence failed", "error", err)
			}
		}
	}
}

// PersistDirty persists every dirty room snapshot through the Persister port.
func (h *Hub) PersistDirty(ctx context.Context) error {
	if h == nil || h.opts.persister == nil {
		return nil
	}
	snapshots := h.collectDirtySnapshots()
	if len(snapshots) == 0 {
		return nil
	}
	var errs []error
	for _, snapshot := range snapshots {
		if err := h.opts.persister.Persist(ctx, snapshot); err != nil {
			errs = append(errs, fmt.Errorf("persist room %s: %w", snapshot.DocumentID, err))
			// Re-mark dirty on failure so the next tick retries.
			h.mu.RLock()
			room := h.rooms[snapshot.DocumentID]
			h.mu.RUnlock()
			if room != nil {
				room.mu.Lock()
				room.dirty = true
				room.mu.Unlock()
			}
		}
	}
	return errors.Join(errs...)
}

func (h *Hub) collectDirtySnapshots() []RoomSnapshot {
	h.mu.RLock()
	rooms := make([]*Room, 0, len(h.rooms))
	for _, room := range h.rooms {
		rooms = append(rooms, room)
	}
	h.mu.RUnlock()
	snapshots := make([]RoomSnapshot, 0, len(rooms))
	now := h.opts.now()
	for _, room := range rooms {
		room.mu.Lock()
		if room.dirty {
			room.dirty = false
			snapshots = append(snapshots, RoomSnapshot{
				DocumentID:  room.id,
				Update:      append([]byte(nil), room.baseUpdate...),
				StateVector: append([]byte(nil), room.stateVector...),
				Users:       len(room.clients),
				PersistedAt: now,
			})
		}
		room.mu.Unlock()
	}
	return snapshots
}

// Rooms returns a sorted snapshot of all online rooms and their users.
func (h *Hub) Rooms() []RoomInfo {
	if h == nil {
		return nil
	}
	h.mu.RLock()
	rooms := make([]*Room, 0, len(h.rooms))
	for _, room := range h.rooms {
		rooms = append(rooms, room)
	}
	h.mu.RUnlock()
	out := make([]RoomInfo, 0, len(rooms))
	for _, room := range rooms {
		info := room.info()
		if len(info.Users) > 0 {
			out = append(out, info)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DocumentID < out[j].DocumentID })
	return out
}

// RoomInfo returns the current online state for documentID.
func (h *Hub) RoomInfo(documentID string) (RoomInfo, bool) {
	if h == nil {
		return RoomInfo{}, false
	}
	h.mu.RLock()
	room := h.rooms[documentID]
	h.mu.RUnlock()
	if room == nil {
		return RoomInfo{}, false
	}
	info := room.info()
	if len(info.Users) == 0 {
		return RoomInfo{}, false
	}
	return info, true
}

// Close terminates all room connections and the persistence ticker.
func (h *Hub) Close(ctx context.Context) error {
	if h == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return nil
	}
	h.closed = true
	rooms := make([]*Room, 0, len(h.rooms))
	for _, room := range h.rooms {
		rooms = append(rooms, room)
	}
	h.mu.Unlock()
	if h.cancel != nil {
		h.cancel()
	}
	for _, room := range rooms {
		room.closeAll()
	}
	done := make(chan struct{})
	go func() {
		h.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (h *Hub) nextClientID() string {
	return uuid.NewString()
}

func (h *Hub) joinRoom(documentID string, client *Client) (*Room, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, ErrClosed
	}
	room := h.rooms[documentID]
	if room == nil {
		room = &Room{
			hub:       h,
			id:        documentID,
			clients:   make(map[*Client]struct{}),
			awareness: make(map[string]json.RawMessage),
		}
		h.rooms[documentID] = room
	}
	room.mu.Lock()
	room.clients[client] = struct{}{}
	room.mu.Unlock()
	h.wg.Add(1)
	return room, nil
}

func (h *Hub) leaveRoom(room *Room, client *Client) {
	if h == nil || room == nil || client == nil {
		return
	}
	var toClose []*Client
	h.mu.Lock()
	room.mu.Lock()
	delete(room.clients, client)
	delete(room.awareness, client.id)
	if len(room.clients) == 0 {
		if h.rooms[room.id] == room {
			delete(h.rooms, room.id)
		}
	}
	users := room.usersLocked()
	var presence []byte
	if len(room.clients) > 0 {
		presence, _ = json.Marshal(map[string]any{"type": "presence", "users": users})
		toClose = room.broadcastTextLocked(presence, nil)
	}
	room.mu.Unlock()
	h.mu.Unlock()
	for _, c := range toClose {
		c.close()
	}
	_ = client
}

// Room is one online document room.
type Room struct {
	hub *Hub
	id  string
	mu  sync.Mutex
	// mergeMu serializes merge RPCs so concurrent updates build on each
	// other instead of racing the base document.
	mergeMu      sync.Mutex
	clients      map[*Client]struct{}
	awareness    map[string]json.RawMessage
	baseUpdate   []byte
	baseSnapshot []byte
	stateVector  []byte
	seq          uint64
	dirty        bool
}

func (r *Room) info() RoomInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	return RoomInfo{DocumentID: r.id, Users: r.usersLocked()}
}

func (r *Room) usersLocked() []UserInfo {
	users := make([]UserInfo, 0, len(r.clients))
	for client := range r.clients {
		users = append(users, UserInfo{
			ClientID: client.id,
			UserID:   client.actor.UserID,
			UserName: client.actor.UserName,
			Access:   client.access,
		})
	}
	sort.Slice(users, func(i, j int) bool { return users[i].ClientID < users[j].ClientID })
	return users
}

func (r *Room) closeAll() {
	r.mu.Lock()
	clients := make([]*Client, 0, len(r.clients))
	for client := range r.clients {
		clients = append(clients, client)
	}
	r.mu.Unlock()
	for _, client := range clients {
		client.close()
	}
}

func (r *Room) broadcastTextLocked(payload []byte, except *Client) []*Client {
	msg := outboundMessage{messageType: 1, data: payload}
	return r.broadcastLocked(msg, except)
}

func (r *Room) broadcastBinaryLocked(payload []byte, except *Client) []*Client {
	msg := outboundMessage{messageType: 2, data: payload}
	return r.broadcastLocked(msg, except)
}

func (r *Room) broadcastLocked(msg outboundMessage, except *Client) []*Client {
	var slow []*Client
	for client := range r.clients {
		if client == except {
			continue
		}
		select {
		case client.out <- msg:
		default:
			slow = append(slow, client)
		}
	}
	return slow
}

func (r *Room) welcomePayload(client *Client) []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	payload, _ := json.Marshal(map[string]any{
		"type":       "welcome",
		"documentId": r.id,
		"clientId":   client.id,
		"seq":        r.seq,
		"users":      r.usersLocked(),
		"baseUpdate": r.baseUpdate,
	})
	return payload
}

func (r *Room) broadcastPresenceLocked(except *Client) []*Client {
	payload, _ := json.Marshal(map[string]any{"type": "presence", "users": r.usersLocked()})
	return r.broadcastTextLocked(payload, except)
}

func (r *Room) handleAwareness(ctx context.Context, client *Client, raw []byte) error {
	var incoming struct {
		Type  string          `json:"type"`
		State json.RawMessage `json:"state"`
	}
	if err := json.Unmarshal(raw, &incoming); err != nil {
		return err
	}
	if len(incoming.State) == 0 || !json.Valid(incoming.State) {
		incoming.State = json.RawMessage(`{}`)
	}
	r.mu.Lock()
	r.awareness[client.id] = append(json.RawMessage(nil), incoming.State...)
	payload, _ := json.Marshal(map[string]any{
		"type":     "awareness",
		"clientId": client.id,
		"userId":   client.actor.UserID,
		"state":    incoming.State,
	})
	slow := r.broadcastTextLocked(payload, client)
	r.mu.Unlock()
	for _, c := range slow {
		c.close()
	}
	return nil
}

func (r *Room) applyUpdate(ctx context.Context, client *Client, payload []byte) error {
	if client.access != AccessEdit {
		r.sendError(client, "forbidden", "read-only room membership cannot write")
		return ErrForbidden
	}
	if len(payload) == 0 {
		r.sendError(client, "invalid_update", "empty update payload")
		return ErrBadFrame
	}
	h := r.hub
	if h == nil || h.opts.merger == nil {
		r.sendError(client, "merge_unavailable", "collab merger is not configured")
		return ErrMergeFailed
	}
	r.mergeMu.Lock()
	defer r.mergeMu.Unlock()
	r.mu.Lock()
	baseUpdate := append([]byte(nil), r.baseUpdate...)
	baseSnapshot := append([]byte(nil), r.baseSnapshot...)
	r.mu.Unlock()
	result, err := h.opts.merger.Merge(ctx, MergeRequest{
		DocumentID:   r.id,
		BaseUpdate:   baseUpdate,
		BaseSnapshot: baseSnapshot,
		Updates:      [][]byte{append([]byte(nil), payload...)},
	})
	if err != nil {
		r.sendError(client, "merge_failed", "collab merge failed")
		return fmt.Errorf("%w: %v", ErrMergeFailed, err)
	}
	merged := result.StateUpdate
	if len(merged) == 0 {
		merged = append([]byte(nil), payload...)
	}
	r.mu.Lock()
	if len(result.StateUpdate) > 0 {
		r.baseUpdate = append([]byte(nil), result.StateUpdate...)
	} else {
		r.baseUpdate = append([]byte(nil), payload...)
	}
	if len(result.Snapshot) > 0 {
		r.baseSnapshot = append([]byte(nil), result.Snapshot...)
	}
	if len(result.StateVector) > 0 {
		r.stateVector = append([]byte(nil), result.StateVector...)
	}
	r.seq++
	seq := r.seq
	r.dirty = true
	frame := make([]byte, 2+len(merged))
	frame[0] = FrameVersion
	frame[1] = FrameUpdate
	copy(frame[2:], merged)
	slow := r.broadcastBinaryLocked(frame, client)
	ack, _ := json.Marshal(map[string]any{
		"type":       "update_ack",
		"seq":        seq,
		"changed":    result.Changed,
		"byteLength": len(merged),
	})
	select {
	case client.out <- outboundMessage{messageType: 1, data: ack}:
	default:
		slow = append(slow, client)
	}
	r.mu.Unlock()
	for _, c := range slow {
		c.close()
	}
	return nil
}

func (r *Room) sendError(client *Client, code, message string) {
	payload, _ := json.Marshal(map[string]any{
		"type":    "error",
		"code":    code,
		"message": message,
	})
	select {
	case client.out <- outboundMessage{messageType: 1, data: payload}:
	default:
		client.close()
	}
}

// ErrBadFrame reports a malformed binary collab frame.
var ErrBadFrame = errors.New("gateway/collab: invalid frame")
