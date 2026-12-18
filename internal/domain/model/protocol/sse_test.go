package protocol_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
)

type chunkedReader struct {
	data   []byte
	offset int
	size   int
}

func (r *chunkedReader) Read(p []byte) (int, error) {
	if r.offset >= len(r.data) {
		return 0, io.EOF
	}
	n := r.size
	if n > len(p) {
		n = len(p)
	}
	if n > len(r.data)-r.offset {
		n = len(r.data) - r.offset
	}
	copy(p, r.data[r.offset:r.offset+n])
	r.offset += n
	return n, nil
}

func readSSE(t *testing.T, r io.Reader) []protocol.SSEEvent {
	t.Helper()
	reader := protocol.NewSSEReader(r)
	var events []protocol.SSEEvent
	for {
		event, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return events
		}
		if err != nil {
			t.Fatalf("SSE reader failed: %v", err)
		}
		events = append(events, event)
	}
}

func TestSSEReaderFixtureAndChunkBoundaries(t *testing.T) {
	data, err := os.ReadFile("testdata/sse_multiline.sse")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	want := []protocol.SSEEvent{
		{
			Event: "message",
			ID:    "evt-1",
			Data:  "{\"line\": \"one\",\n\"line\": \"two\"}",
		},
		{
			Data: protocol.SSEDone,
			Done: true,
		},
	}

	if got := readSSE(t, bytes.NewReader(data)); !reflect.DeepEqual(got, want) {
		t.Fatalf("whole fixture:\n got: %#v\nwant: %#v", got, want)
	}

	for chunkSize := 1; chunkSize <= 7; chunkSize++ {
		got := readSSE(t, &chunkedReader{data: data, size: chunkSize})
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("chunk size %d:\n got: %#v\nwant: %#v", chunkSize, got, want)
		}
	}
}

func TestSSEReaderCRLFAndComments(t *testing.T) {
	data, err := os.ReadFile("testdata/sse_multiline.sse")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	input := ": standalone comment\r\n\r\n" + strings.ReplaceAll(string(data), "\n", "\r\n")
	got := readSSE(t, strings.NewReader(input))
	if len(got) != 2 {
		t.Fatalf("expected 2 events, got %d: %#v", len(got), got)
	}
	if got[0].Event != "message" || got[0].ID != "evt-1" {
		t.Fatalf("unexpected first event metadata: %#v", got[0])
	}
	if got[0].Data != "{\"line\": \"one\",\n\"line\": \"two\"}" {
		t.Fatalf("unexpected multi-line data: %q", got[0].Data)
	}
	if !got[1].Done || got[1].Data != protocol.SSEDone {
		t.Fatalf("unexpected done event: %#v", got[1])
	}
}

func TestSSEReaderDispatchesFinalDataWithoutBlankLine(t *testing.T) {
	reader := protocol.NewSSEReader(strings.NewReader("data: tail"))
	event, err := reader.Next()
	if err != nil {
		t.Fatalf("read final event: %v", err)
	}
	if event.Data != "tail" {
		t.Fatalf("unexpected data: %q", event.Data)
	}
	if _, err := reader.Next(); !errors.Is(err, io.EOF) {
		t.Fatalf("expected EOF after final event, got %v", err)
	}
}
