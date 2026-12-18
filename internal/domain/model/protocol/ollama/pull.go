package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
)

// PullProgress is one decoded /api/pull NDJSON progress line.
type PullProgress struct {
	Status    string `json:"status,omitempty"`
	Digest    string `json:"digest,omitempty"`
	Total     int64  `json:"total,omitempty"`
	Completed int64  `json:"completed,omitempty"`
	Error     string `json:"error,omitempty"`
}

// PullEmitFunc receives decoded pull progress lines in stream order. Returning a
// non-nil error stops decoding.
type PullEmitFunc func(PullProgress) error

// PullDecoder decodes the /api/pull NDJSON progress stream independently from
// the chat event decoder.
type PullDecoder struct{}

// NewPullDecoder returns a PullDecoder. The zero value is usable too.
func NewPullDecoder() *PullDecoder {
	return &PullDecoder{}
}

// Decode reads an /api/pull NDJSON stream. Lines with an error field are
// emitted with Error populated and stop decoding.
func (PullDecoder) Decode(ctx context.Context, r io.Reader, emit PullEmitFunc) error {
	if r == nil {
		return &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "ollama: nil pull stream",
		}
	}
	if emit == nil {
		return &protocol.Error{
			Category: protocol.ErrorCategoryProtocol,
			Message:  "ollama: nil pull progress sink",
		}
	}

	reader := newLineReader(r)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}

		line, err := reader.next()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("ollama: read pull stream: %w", err)
		}

		var payload struct {
			Status    string          `json:"status"`
			Digest    string          `json:"digest"`
			Total     int64           `json:"total"`
			Completed int64           `json:"completed"`
			Error     json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal(line, &payload); err != nil {
			return fmt.Errorf("ollama: decode pull progress: %w", err)
		}

		progress := PullProgress{
			Status:    payload.Status,
			Digest:    payload.Digest,
			Total:     payload.Total,
			Completed: payload.Completed,
		}
		hasError := hasJSONValue(payload.Error)
		if hasError {
			progress.Error = decodePullError(payload.Error)
		}

		if err := emit(progress); err != nil {
			return err
		}
		if hasError {
			return nil
		}
	}
}

func decodePullError(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	if trimmed[0] == '"' {
		var text string
		if err := json.Unmarshal(trimmed, &text); err == nil {
			return text
		}
	}
	if trimmed[0] == '{' {
		var object struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal(trimmed, &object); err == nil && object.Message != "" {
			return object.Message
		}
	}
	return strings.TrimSpace(string(trimmed))
}
