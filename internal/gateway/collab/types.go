// Package collab implements the Collab Room WS proxy: online rooms/users,
// awareness broadcasting, and incremental binary update routing to the Rust
// lobe-collab engine through a clear gRPC port.
package collab

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// Access is the room access level resolved for one authenticated actor.
type Access string

const (
	// AccessNone denies access to the room.
	AccessNone Access = "none"
	// AccessView allows joining and receiving updates/awareness but not writing.
	AccessView Access = "view"
	// AccessEdit allows joining, writing updates and awareness.
	AccessEdit Access = "edit"
)

const (
	// FrameVersion is the first byte of every binary collab frame.
	FrameVersion byte = 1
	// FrameUpdate is the binary frame kind carrying a Yjs v1 update.
	FrameUpdate byte = 1
)

var (
	// ErrUnauthorized fails closed when no authenticated actor is present.
	ErrUnauthorized = errors.New("gateway/collab: unauthenticated")
	// ErrForbidden denies room access or read-only writes.
	ErrForbidden = errors.New("gateway/collab: forbidden")
	// ErrInvalidRoom rejects missing document ids.
	ErrInvalidRoom = errors.New("gateway/collab: invalid room id")
	// ErrMergeFailed reports the merger port failed.
	ErrMergeFailed = errors.New("gateway/collab: merge failed")
	// ErrClosed reports a stopped hub.
	ErrClosed = errors.New("gateway/collab: closed")
)

// Actor is the verified user identity passed to the room authorizer.
type Actor struct {
	UserID      string `json:"userId"`
	WorkspaceID string `json:"workspaceId,omitempty"`
	UserName    string `json:"userName,omitempty"`
}

// Authenticator authenticates the WS upgrade request. Production wires the
// gateway HTTP authn pipeline here.
type Authenticator func(ctx context.Context, req *http.Request) (Actor, error)

// Authorizer resolves a document's room access for actor.
type Authorizer interface {
	Authorize(ctx context.Context, actor Actor, documentID string) (Access, error)
}

// AuthorizerFunc adapts a function to Authorizer.
type AuthorizerFunc func(ctx context.Context, actor Actor, documentID string) (Access, error)

// Authorize implements Authorizer.
func (f AuthorizerFunc) Authorize(ctx context.Context, actor Actor, documentID string) (Access, error) {
	if f == nil {
		return AccessNone, nil
	}
	return f(ctx, actor, documentID)
}

// MergeRequest carries incremental binary updates for one document to the
// Rust lobe-collab rpc (WorkerService.ApplyCollabUpdates).
type MergeRequest struct {
	DocumentID   string
	BaseUpdate   []byte
	BaseSnapshot []byte
	Updates      [][]byte
}

// MergeResult is the merged document state returned by the merger port.
type MergeResult struct {
	Snapshot    []byte
	StateUpdate []byte
	StateVector []byte
	Changed     bool
}

// Merger is the internal gRPC port to lobe-collab / yrs. It never implements
// CRDT merging itself.
type Merger interface {
	Merge(ctx context.Context, req MergeRequest) (MergeResult, error)
}

// RoomSnapshot is the periodic persistence payload.
type RoomSnapshot struct {
	DocumentID  string
	Update      []byte
	StateVector []byte
	Users       int
	PersistedAt time.Time
}

// Persister receives periodic room snapshots (fake in tests, PG projection in
// a later wiring step).
type Persister interface {
	Persist(ctx context.Context, snapshot RoomSnapshot) error
}

// PersisterFunc adapts a function to Persister.
type PersisterFunc func(ctx context.Context, snapshot RoomSnapshot) error

// Persist implements Persister.
func (f PersisterFunc) Persist(ctx context.Context, snapshot RoomSnapshot) error {
	if f == nil {
		return nil
	}
	return f(ctx, snapshot)
}

// UserInfo is one online room participant.
type UserInfo struct {
	ClientID string `json:"clientId"`
	UserID   string `json:"userId"`
	UserName string `json:"userName,omitempty"`
	Access   Access `json:"access"`
}

// RoomInfo is the public description of one online room.
type RoomInfo struct {
	DocumentID string     `json:"documentId"`
	Users      []UserInfo `json:"users"`
}
