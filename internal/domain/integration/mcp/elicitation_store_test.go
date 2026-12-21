package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/integration/mcp/core"
)

type countingStore struct {
	inner   *MemoryElicitationStore
	mu      sync.Mutex
	creates int
	gets    int
	updates int
}

func newCountingStore() *countingStore {
	return &countingStore{inner: NewMemoryElicitationStore()}
}

func (s *countingStore) Create(ctx context.Context, id string, payload []byte) error {
	s.mu.Lock()
	s.creates++
	s.mu.Unlock()
	return s.inner.Create(ctx, id, payload)
}

func (s *countingStore) Get(ctx context.Context, id string) ([]byte, uint64, error) {
	s.mu.Lock()
	s.gets++
	s.mu.Unlock()
	return s.inner.Get(ctx, id)
}

func (s *countingStore) Update(ctx context.Context, id string, expected uint64, payload []byte) (uint64, error) {
	s.mu.Lock()
	s.updates++
	s.mu.Unlock()
	return s.inner.Update(ctx, id, expected, payload)
}

func (s *countingStore) Delete(ctx context.Context, id string) error {
	return s.inner.Delete(ctx, id)
}

func (s *countingStore) counts() (creates, gets, updates int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.creates, s.gets, s.updates
}

func TestElicitationStoreInjectionAndRestartPersistence(t *testing.T) {
	t.Parallel()
	store := newCountingStore()
	service1 := NewElicitationService(ElicitationServiceOptions{Store: store})
	transport := newFakeTransport(true)
	client := initializeModernClient(t, transport, ClientOptions{
		ElicitationEnabled: true,
		Elicitation:        service1,
	})
	defer func() { _ = client.Close() }()
	harness := startHarness(t, transport, func(index int, _ core.Message) (any, *core.RPCError) {
		if index == 0 {
			return formInputRequiredResult("Label?", hiddenRequestState, nil), nil
		}
		return map[string]any{
			"resultType": "complete",
			"content":    []map[string]any{{"type": "text", "text": "restarted-ok"}},
		}, nil
	})
	defer harness.Close()

	params := core.CallToolParams{Name: "form"}
	_, pending, err := client.StartToolCall(context.Background(), params, CallOptions{})
	if err != nil || pending == nil {
		t.Fatalf("StartToolCall = %+v, %v", pending, err)
	}
	creates, _, _ := store.counts()
	if creates == 0 {
		t.Fatal("store Create was not called")
	}
	if _, err := service1.Resolve(context.Background(), pending.ID, "res-1", map[string]core.ElicitResult{
		"details": {Action: core.ElicitActionAccept, Content: map[string]any{"label": "hello"}},
	}); err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	// A new service instance over the same store can finish the continuation.
	service2 := NewElicitationService(ElicitationServiceOptions{Store: store})
	stored, err := service2.Get(context.Background(), pending.ID)
	if err != nil || stored.Status != ElicitationStatusResolving {
		t.Fatalf("service2 Get = %+v, %v", stored, err)
	}
	result, next, err := client.ResumeToolCall(context.Background(), params, pending.ID, CallOptions{
		Elicitation: service2,
	})
	if err != nil || next != nil || result == nil || result.Content[0].Text != "restarted-ok" {
		t.Fatalf("Resume with service2 = %+v, %+v, %v", result, next, err)
	}
	finalState, err := service2.Get(context.Background(), pending.ID)
	if err != nil || finalState.Status != ElicitationStatusResolved {
		t.Fatalf("final state = %+v, %v", finalState, err)
	}
	_, gets, updates := store.counts()
	if gets == 0 || updates == 0 {
		t.Fatalf("store usage creates=%d gets=%d updates=%d", creates, gets, updates)
	}
}

type failingStore struct{}

func (failingStore) Create(context.Context, string, []byte) error {
	return errors.New("redis://user:pass@internal.example token=secret-value")
}

func (failingStore) Get(context.Context, string) ([]byte, uint64, error) {
	return nil, 0, errors.New("redis://user:pass@internal.example token=secret-value")
}

func (failingStore) Update(context.Context, string, uint64, []byte) (uint64, error) {
	return 0, errors.New("redis://user:pass@internal.example token=secret-value")
}

func (failingStore) Delete(context.Context, string) error {
	return errors.New("redis://user:pass@internal.example token=secret-value")
}

func TestElicitationStoreErrorsAreSanitized(t *testing.T) {
	t.Parallel()
	service := NewElicitationService(ElicitationServiceOptions{Store: failingStore{}})
	_, err := service.Get(context.Background(), "elc_missing")
	if err == nil || errorKindOf(t, err) != ErrorKindInternal {
		t.Fatalf("Get err = %v", err)
	}
	for _, forbidden := range []string{"redis", "pass", "internal.example", "secret-value"} {
		if strings.Contains(err.Error(), forbidden) {
			t.Fatalf("store error leaked %q: %v", forbidden, err)
		}
	}
	_, err = service.suspend(context.Background(), suspension{
		Kind:     ElicitationKindModernInputRequired,
		Round:    1,
		Requests: map[string]core.ElicitRequest{"input": legacyFormElicitRequest()},
		Deadline: time.Now().Add(time.Minute),
	})
	if err == nil || errorKindOf(t, err) != ErrorKindInternal || strings.Contains(err.Error(), "internal.example") {
		t.Fatalf("suspend store err = %v", err)
	}
}

func TestMemoryElicitationStoreCopiesAndCAS(t *testing.T) {
	t.Parallel()
	store := NewMemoryElicitationStore()
	ctx := context.Background()
	payload := []byte(`{"one":1}`)
	if err := store.Create(ctx, "id", payload); err != nil {
		t.Fatalf("Create: %v", err)
	}
	payload[0] = 'X'
	loaded, version, err := store.Get(ctx, "id")
	if err != nil || version != 1 || string(loaded) != `{"one":1}` {
		t.Fatalf("Get = %s, %d, %v", loaded, version, err)
	}
	if _, err := store.Update(ctx, "id", version+1, []byte(`{}`)); !errors.Is(err, ErrElicitationConflict) {
		t.Fatalf("stale Update err = %v", err)
	}
	nextVersion, err := store.Update(ctx, "id", version, []byte(`{"two":2}`))
	if err != nil || nextVersion != version+1 {
		t.Fatalf("Update = %d, %v", nextVersion, err)
	}
	if err := store.Create(ctx, "id", []byte(`{}`)); !errors.Is(err, ErrElicitationConflict) {
		t.Fatalf("duplicate Create err = %v", err)
	}
	if err := store.Delete(ctx, "missing"); !errors.Is(err, ErrElicitationNotFound) {
		t.Fatalf("Delete missing err = %v", err)
	}
	if _, _, err := store.Get(ctx, "missing"); !errors.Is(err, ErrElicitationNotFound) {
		t.Fatalf("Get missing err = %v", err)
	}
}

func legacyFormElicitRequest() core.ElicitRequest {
	return core.ElicitRequest{
		Mode:    core.ElicitModeForm,
		Message: "Label?",
		RequestedSchema: &core.FormSchema{
			Type:       "object",
			Properties: map[string]core.FormField{"label": {Type: "string"}},
			Required:   []string{"label"},
		},
	}
}

func TestCallToolNonInteractiveReturnsPublicInputRequiredError(t *testing.T) {
	t.Parallel()
	transport := newFakeTransport(true)
	service := NewElicitationService(ElicitationServiceOptions{})
	client := initializeModernClient(t, transport, ClientOptions{
		ElicitationEnabled: true,
		Elicitation:        service,
	})
	defer func() { _ = client.Close() }()
	harness := startHarness(t, transport, func(index int, _ core.Message) (any, *core.RPCError) {
		if index == 0 {
			return formInputRequiredResult("Label?", hiddenRequestState, nil), nil
		}
		return map[string]any{
			"resultType": "complete",
			"content":    []map[string]any{{"type": "text", "text": "ok"}},
		}, nil
	})
	defer harness.Close()

	_, callErr := client.CallTool(context.Background(), core.CallToolParams{Name: "form"}, CallOptions{})
	var inputRequired *InputRequiredError
	if !errors.As(callErr, &inputRequired) {
		t.Fatalf("expected InputRequiredError, got %v", callErr)
	}
	if inputRequired.Pending.Status != ElicitationStatusPending || inputRequired.Pending.ID == "" {
		t.Fatalf("pending = %+v", inputRequired.Pending)
	}
	raw, _ := json.Marshal(inputRequired)
	if strings.Contains(string(raw), hiddenRequestState) || strings.Contains(string(raw), "requestState") {
		t.Fatalf("InputRequiredError leaked requestState: %s", raw)
	}
	if harness.RequestCount() != 1 {
		t.Fatalf("non-interactive call resumed automatically: %d", harness.RequestCount())
	}
}
