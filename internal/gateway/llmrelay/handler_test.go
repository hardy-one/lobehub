package llmrelay

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	platformrelay "github.com/hardy-one/lobehub-native/internal/platform/redis/llmrelay"
)

type fakeRelayStore struct {
	payload []byte
	owner   string
	loadErr error
	ack     platformrelay.Ack
	saveErr error
	gotBody []byte
}

func (s *fakeRelayStore) LoadPayload(context.Context, string) ([]byte, string, error) {
	return s.payload, s.owner, s.loadErr
}

func (s *fakeRelayStore) Append(
	_ context.Context,
	_, _ string,
	seq int64,
	body []byte,
) (platformrelay.Ack, error) {
	s.gotBody = append([]byte(nil), body...)
	if s.saveErr != nil {
		return platformrelay.Ack{}, s.saveErr
	}
	ack := s.ack
	if ack.AckSeq == 0 {
		ack.AckSeq = seq
	}
	return ack, nil
}

type fakeLeaseVerifier struct{}

func (fakeLeaseVerifier) Verify(token, callID string) (*authn.LLMRelayLeaseClaims, error) {
	if token != "lease" || callID != "op:1" {
		return nil, authn.ErrInvalidCredential
	}
	return &authn.LLMRelayLeaseClaims{CallID: callID, UserID: "user_1"}, nil
}

func TestPayloadAuthorizationAndStreamingResponse(t *testing.T) {
	store := &fakeRelayStore{payload: []byte(`{"model":"local"}`), owner: "user_1"}
	handler, err := NewHandler(store, fakeLeaseVerifier{})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/llm-relay/op:1/payload", nil)
	req.SetPathValue("callID", "op:1")
	req.Header.Set("x-llm-relay-lease", "lease")
	rec := httptest.NewRecorder()
	handler.Payload(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"model":"local"}` {
		t.Fatalf("Payload = %d %q", rec.Code, rec.Body.String())
	}

	store.owner = "someone_else"
	rec = httptest.NewRecorder()
	handler.Payload(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("wrong owner status = %d", rec.Code)
	}

	req.Header.Del("x-llm-relay-lease")
	rec = httptest.NewRecorder()
	handler.Payload(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing lease status = %d", rec.Code)
	}
}

func TestChunksClaimLimitsAndErrorMapping(t *testing.T) {
	store := &fakeRelayStore{}
	handler, err := NewHandler(store, fakeLeaseVerifier{})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	request := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/llm-relay/op:1/chunks", strings.NewReader(body))
		req.SetPathValue("callID", "op:1")
		req.Header.Set("x-llm-relay-lease", "lease")
		rec := httptest.NewRecorder()
		handler.Chunks(rec, req)
		return rec
	}
	rec := request(`{"chunks":[],"clientId":"c1","seq":1}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid chunks = %d %s", rec.Code, rec.Body.String())
	}
	var ack platformrelay.Ack
	if err := json.Unmarshal(rec.Body.Bytes(), &ack); err != nil || ack.AckSeq != 1 {
		t.Fatalf("ack = %+v, %v", ack, err)
	}
	if rec := request(`{"chunks":[],"clientId":"","seq":1}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid body = %d", rec.Code)
	}
	if rec := request(`{"chunks":[],"clientId":"c1","seq":1,"final":{"reason":"bad"}}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid final = %d", rec.Code)
	}

	handler.maxBatch = 10
	if rec := request(`{"chunks":[],"clientId":"c1","seq":1}`); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized batch = %d", rec.Code)
	}
	handler.maxBatch = platformrelay.MaxBatchBytes

	store.saveErr = platformrelay.ErrClaimed
	if rec := request(`{"chunks":[],"clientId":"c1","seq":1}`); rec.Code != http.StatusConflict {
		t.Fatalf("claimed = %d", rec.Code)
	}
	store.saveErr = platformrelay.ErrClosed
	if rec := request(`{"chunks":[],"clientId":"c1","seq":1}`); rec.Code != http.StatusGone {
		t.Fatalf("closed = %d", rec.Code)
	}
	store.saveErr = errors.New("boom")
	if rec := request(`{"chunks":[],"clientId":"c1","seq":1}`); rec.Code != http.StatusInternalServerError {
		t.Fatalf("internal = %d", rec.Code)
	}
}
