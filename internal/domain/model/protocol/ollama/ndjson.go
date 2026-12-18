// Package ollama implements the Ollama /api/chat NDJSON stream adapter and the
// /api/pull progress stream decoder.
package ollama

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

type lineReader struct {
	reader *bufio.Reader
}

func newLineReader(r io.Reader) *lineReader {
	if r == nil {
		return &lineReader{}
	}
	if buffered, ok := r.(*bufio.Reader); ok {
		return &lineReader{reader: buffered}
	}
	return &lineReader{reader: bufio.NewReader(r)}
}

// next returns the next non-empty JSON line, preserving a final line without a
// trailing newline. It skips blank lines and returns io.EOF at the end.
func (r *lineReader) next() ([]byte, error) {
	if r == nil || r.reader == nil {
		return nil, io.EOF
	}
	for {
		line, err := r.reader.ReadBytes('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 {
			return trimmed, nil
		}
		if errors.Is(err, io.EOF) {
			return nil, io.EOF
		}
	}
}
