package protocol

import (
	"bufio"
	"errors"
	"io"
	"strconv"
	"strings"
)

// SSEDone is the OpenAI sentinel that terminates a streaming response.
const SSEDone = "[DONE]"

// SSEEvent is one dispatched Server-Sent Events block. Data is the value of all
// data fields in the block joined with "\n".
type SSEEvent struct {
	Event string
	Data  string
	ID    string
	Retry int
	Done  bool
}

// SSEReader incrementally parses an SSE byte stream. It handles LF, CRLF, and
// CR line endings, ignores comment lines, combines multi-line data fields, and
// preserves partial lines across chunk boundaries.
type SSEReader struct {
	reader *bufio.Reader
}

// NewSSEReader returns a reader over r. A nil r yields io.EOF from Next.
func NewSSEReader(r io.Reader) *SSEReader {
	if r == nil {
		return &SSEReader{}
	}
	if buffered, ok := r.(*bufio.Reader); ok {
		return &SSEReader{reader: buffered}
	}
	return &SSEReader{reader: bufio.NewReader(r)}
}

// Next returns the next SSE block. Comment-only blocks are skipped. The method
// returns io.EOF after the final block.
func (r *SSEReader) Next() (SSEEvent, error) {
	if r == nil || r.reader == nil {
		return SSEEvent{}, io.EOF
	}

	var (
		event   SSEEvent
		data    []string
		hasData bool
	)

	for {
		line, err := r.readLine()
		if err != nil {
			if errors.Is(err, io.EOF) {
				if hasData {
					break
				}
				return SSEEvent{}, io.EOF
			}
			return SSEEvent{}, err
		}

		if line == "" {
			if hasData {
				break
			}
			event = SSEEvent{}
			data = nil
			continue
		}

		if strings.HasPrefix(line, ":") {
			continue
		}

		field, value, found := strings.Cut(line, ":")
		if !found {
			field, value = line, ""
		} else {
			value = strings.TrimPrefix(value, " ")
		}

		switch field {
		case "data":
			data = append(data, value)
			hasData = true
		case "event":
			event.Event = value
		case "id":
			event.ID = value
		case "retry":
			if retry, parseErr := strconv.Atoi(value); parseErr == nil {
				event.Retry = retry
			}
		}
	}

	event.Data = strings.Join(data, "\n")
	event.Done = event.Data == SSEDone
	return event, nil
}

func (r *SSEReader) readLine() (string, error) {
	var line []byte
	for {
		b, err := r.reader.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) && len(line) > 0 {
				return string(line), nil
			}
			return "", err
		}

		switch b {
		case '\n':
			return string(line), nil
		case '\r':
			if next, peekErr := r.reader.Peek(1); peekErr == nil && len(next) > 0 && next[0] == '\n' {
				_, _ = r.reader.ReadByte()
			}
			return string(line), nil
		default:
			line = append(line, b)
		}
	}
}
