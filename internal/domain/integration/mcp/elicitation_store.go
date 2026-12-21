package mcp

import (
	"context"
	"errors"
	"sync"
)

var (
	// ErrElicitationNotFound is returned by an ElicitationStore when an id is absent.
	ErrElicitationNotFound = errors.New("mcp elicitation not found")
	// ErrElicitationConflict is returned when a compare-and-swap version is stale.
	ErrElicitationConflict = errors.New("mcp elicitation version conflict")
)

// ElicitationStore persists private elicitation state as an opaque payload.
// Implementations must treat the payload as opaque bytes; Redis/PG adapters
// can store it through their existing platform boundaries. Version is a
// compare-and-swap token incremented by Update.
type ElicitationStore interface {
	Create(ctx context.Context, id string, payload []byte) error
	Get(ctx context.Context, id string) (payload []byte, version uint64, err error)
	Update(ctx context.Context, id string, expectedVersion uint64, payload []byte) (version uint64, err error)
	Delete(ctx context.Context, id string) error
}

// MemoryElicitationStore is an in-memory ElicitationStore for tests and
// single-process use.
type MemoryElicitationStore struct {
	mu      sync.Mutex
	entries map[string]memoryElicitationEntry
}

type memoryElicitationEntry struct {
	payload []byte
	version uint64
}

// NewMemoryElicitationStore creates an empty in-memory store.
func NewMemoryElicitationStore() *MemoryElicitationStore {
	return &MemoryElicitationStore{entries: make(map[string]memoryElicitationEntry)}
}

// Create stores a new elicitation payload.
func (s *MemoryElicitationStore) Create(_ context.Context, id string, payload []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.entries[id]; exists {
		return ErrElicitationConflict
	}
	s.entries[id] = memoryElicitationEntry{
		payload: append([]byte(nil), payload...),
		version: 1,
	}
	return nil
}

// Get loads a copied payload and its current version.
func (s *MemoryElicitationStore) Get(_ context.Context, id string) ([]byte, uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, exists := s.entries[id]
	if !exists {
		return nil, 0, ErrElicitationNotFound
	}
	return append([]byte(nil), entry.payload...), entry.version, nil
}

// Update replaces a payload when expectedVersion matches.
func (s *MemoryElicitationStore) Update(
	_ context.Context,
	id string,
	expectedVersion uint64,
	payload []byte,
) (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, exists := s.entries[id]
	if !exists {
		return 0, ErrElicitationNotFound
	}
	if entry.version != expectedVersion {
		return 0, ErrElicitationConflict
	}
	entry.payload = append([]byte(nil), payload...)
	entry.version++
	s.entries[id] = entry
	return entry.version, nil
}

// Delete removes an entry.
func (s *MemoryElicitationStore) Delete(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.entries[id]; !exists {
		return ErrElicitationNotFound
	}
	delete(s.entries, id)
	return nil
}
