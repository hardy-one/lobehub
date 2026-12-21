package mcp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
)

const defaultMaxStdioLineBytes = 8 << 20

// StdioTransport frames newline-delimited JSON-RPC messages over a duplex
// byte stream. The stream may come from a local process or a future device
// relay; this package performs no process management itself.
type StdioTransport struct {
	stream  io.ReadWriteCloser
	reader  *bufio.Reader
	maxLine int

	writeMu sync.Mutex
	mu      sync.Mutex
	closed  bool
	done    chan struct{}
	once    sync.Once
}

// NewStdioTransport wraps stream with newline-delimited JSON-RPC framing.
func NewStdioTransport(stream io.ReadWriteCloser) *StdioTransport {
	return &StdioTransport{
		stream:  stream,
		reader:  bufio.NewReader(stream),
		maxLine: defaultMaxStdioLineBytes,
		done:    make(chan struct{}),
	}
}

// Send writes one JSON-RPC message followed by a newline.
func (t *StdioTransport) Send(ctx context.Context, message []byte) error {
	if err := ctx.Err(); err != nil {
		return contextError("send", err)
	}
	t.mu.Lock()
	closed := t.closed
	t.mu.Unlock()
	if closed {
		return transportClosedError
	}
	if len(message) > t.maxLine {
		return protocolError("send", "MCP message exceeds the maximum message size")
	}
	payload := make([]byte, 0, len(message)+1)
	payload = append(payload, message...)
	payload = append(payload, '\n')
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	if _, err := writeAll(t.stream, payload); err != nil {
		if t.isClosed() {
			return transportClosedError
		}
		return normalizeError("send", err)
	}
	return nil
}

func writeAll(writer io.Writer, payload []byte) (int, error) {
	written := 0
	for written < len(payload) {
		n, err := writer.Write(payload[written:])
		written += n
		if err != nil {
			return written, err
		}
		if n == 0 {
			return written, io.ErrShortWrite
		}
	}
	return written, nil
}

// Receive reads the next non-empty newline-delimited JSON-RPC message.
func (t *StdioTransport) Receive(ctx context.Context) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, contextError("receive", err)
	}
	for {
		line, err := t.readLine()
		if err != nil {
			if t.isClosed() {
				return nil, transportClosedError
			}
			if errors.Is(err, io.EOF) {
				return nil, io.EOF
			}
			return nil, normalizeError("receive", err)
		}
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		if len(line) > t.maxLine {
			return nil, protocolError("receive", "MCP message exceeds the maximum message size")
		}
		out := make([]byte, len(line))
		copy(out, line)
		return out, nil
	}
}

func (t *StdioTransport) readLine() ([]byte, error) {
	var line []byte
	for {
		part, err := t.reader.ReadSlice('\n')
		line = append(line, part...)
		if len(line) > t.maxLine {
			return nil, errSSELineTooLong
		}
		switch {
		case err == nil:
			return line, nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF) && len(line) > 0:
			return line, nil
		default:
			return nil, err
		}
	}
}

func (t *StdioTransport) isClosed() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.closed
}

// Close closes the underlying stream.
func (t *StdioTransport) Close() error {
	var closeErr error
	t.once.Do(func() {
		t.mu.Lock()
		t.closed = true
		t.mu.Unlock()
		close(t.done)
		if t.stream != nil {
			closeErr = t.stream.Close()
		}
	})
	return closeErr
}
