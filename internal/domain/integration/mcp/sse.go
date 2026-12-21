package mcp

import (
	"bufio"
	"errors"
	"io"
	"strconv"
	"strings"
)

const defaultMaxSSELineBytes = 1 << 20

var errSSELineTooLong = errors.New("SSE line exceeds maximum length")

type sseEvent struct {
	Event string
	Data  string
	ID    string
}

// sseParser incrementally parses Server-Sent Events blocks. It accepts LF,
// CRLF and CR line endings, joins multi-line data fields and ignores comments.
type sseParser struct {
	reader  *bufio.Reader
	maxLine int
}

func newSSEParser(reader io.Reader, maxLine int) *sseParser {
	if maxLine <= 0 {
		maxLine = defaultMaxSSELineBytes
	}
	return &sseParser{
		reader:  bufio.NewReader(reader),
		maxLine: maxLine,
	}
}

func (p *sseParser) Next() (sseEvent, error) {
	var (
		event   sseEvent
		data    []string
		hasData bool
	)
	for {
		line, err := p.readLine()
		if err != nil {
			if errors.Is(err, io.EOF) {
				if hasData {
					event.Data = strings.Join(data, "\n")
					return event, nil
				}
				return sseEvent{}, io.EOF
			}
			return sseEvent{}, err
		}
		if line == "" {
			if hasData {
				event.Data = strings.Join(data, "\n")
				return event, nil
			}
			event = sseEvent{}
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
			_, _ = strconv.Atoi(value)
		}
	}
}

func (p *sseParser) readLine() (string, error) {
	var line []byte
	for {
		next, err := p.reader.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) && len(line) > 0 {
				return string(line), nil
			}
			return "", err
		}
		switch next {
		case '\n':
			return string(line), nil
		case '\r':
			peeked, peekErr := p.reader.Peek(1)
			if peekErr == nil && len(peeked) > 0 && peeked[0] == '\n' {
				_, _ = p.reader.ReadByte()
			}
			return string(line), nil
		default:
			line = append(line, next)
			if len(line) > p.maxLine {
				return "", errSSELineTooLong
			}
		}
	}
}
