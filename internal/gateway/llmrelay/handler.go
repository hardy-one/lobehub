// Package llmrelay exposes the device-facing LLM relay HTTP endpoints.
package llmrelay

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	platformrelay "github.com/hardy-one/lobehub-native/internal/platform/redis/llmrelay"
)

// Store is the backend consumed by the relay handlers.
type Store interface {
	LoadPayload(ctx context.Context, callID string) ([]byte, string, error)
	Append(ctx context.Context, callID, clientID string, seq int64, body []byte) (platformrelay.Ack, error)
}

// LeaseVerifier verifies the per-call HMAC lease capability.
type LeaseVerifier interface {
	Verify(token, expectedCallID string) (*authn.LLMRelayLeaseClaims, error)
}

// Handler serves payload downloads and ordered chunk uploads.
type Handler struct {
	store    Store
	verifier LeaseVerifier
	maxBatch int64
}

// NewHandler validates dependencies.
func NewHandler(store Store, verifier LeaseVerifier) (*Handler, error) {
	if store == nil {
		return nil, errors.New("llmrelay: store is required")
	}
	if verifier == nil {
		return nil, errors.New("llmrelay: lease verifier is required")
	}
	return &Handler{
		store:    store,
		verifier: verifier,
		maxBatch: platformrelay.MaxBatchBytes,
	}, nil
}

// Payload handles GET /llm-relay/{callID}/payload.
func (h *Handler) Payload(w http.ResponseWriter, req *http.Request) {
	callID, claims, ok := h.authorize(w, req)
	if !ok {
		return
	}
	payload, owner, err := h.store.LoadPayload(req.Context(), callID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	if owner != claims.UserID {
		writeError(w, http.StatusForbidden, "Forbidden")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
}

// Chunks handles POST /llm-relay/{callID}/chunks.
func (h *Handler) Chunks(w http.ResponseWriter, req *http.Request) {
	callID, _, ok := h.authorize(w, req)
	if !ok {
		return
	}
	if req.ContentLength > h.maxBatch {
		writeError(w, http.StatusRequestEntityTooLarge, "Batch too large")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, req.Body, h.maxBatch))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "Batch too large")
			return
		}
		writeError(w, http.StatusBadRequest, "Invalid body")
		return
	}
	batch, err := parseBatch(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ack, err := h.store.Append(req.Context(), callID, batch.ClientID, batch.Seq, body)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ack)
}

func (h *Handler) authorize(w http.ResponseWriter, req *http.Request) (string, *authn.LLMRelayLeaseClaims, bool) {
	callID := strings.TrimSpace(req.PathValue("callID"))
	if callID == "" {
		writeError(w, http.StatusBadRequest, "Missing callId")
		return "", nil, false
	}
	token := req.Header.Get(platformrelay.LeaseHeader)
	claims, err := h.verifier.Verify(token, callID)
	if err != nil {
		if errors.Is(err, authn.ErrMisconfigured) {
			writeError(w, http.StatusServiceUnavailable, "Relay unavailable")
			return "", nil, false
		}
		writeError(w, http.StatusUnauthorized, "Invalid or expired lease")
		return "", nil, false
	}
	return callID, claims, true
}

type batchRequest struct {
	Chunks   []json.RawMessage `json:"chunks"`
	ClientID string            `json:"clientId"`
	Final    *finalBatch       `json:"final"`
	Seq      int64             `json:"seq"`
}

type finalBatch struct {
	Error  json.RawMessage `json:"error"`
	Reason string          `json:"reason"`
}

func parseBatch(body []byte) (*batchRequest, error) {
	decoder := json.NewDecoder(strings.NewReader(string(body)))
	var batch batchRequest
	if err := decoder.Decode(&batch); err != nil {
		return nil, errors.New("Invalid JSON")
	}
	if batch.ClientID == "" || batch.Seq <= 0 || batch.Chunks == nil {
		return nil, errors.New("Invalid body")
	}
	if batch.Final != nil {
		switch batch.Final.Reason {
		case "aborted", "done", "error":
		default:
			return nil, errors.New("Invalid body")
		}
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, errors.New("Invalid JSON")
	}
	return &batch, nil
}

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, platformrelay.ErrClosed):
		writeJSON(w, http.StatusGone, map[string]any{"cancel": true, "error": "Call is closed"})
	case errors.Is(err, platformrelay.ErrClaimed):
		writeJSON(w, http.StatusConflict, map[string]any{"cancel": true, "error": "Call claimed by another client"})
	case errors.Is(err, platformrelay.ErrTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "Call output too large")
	case errors.Is(err, platformrelay.ErrForbidden):
		writeError(w, http.StatusForbidden, "Forbidden")
	case errors.Is(err, platformrelay.ErrAvailable):
		writeError(w, http.StatusServiceUnavailable, "Redis unavailable")
	default:
		writeError(w, http.StatusInternalServerError, "Relay failed")
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
