// Package bedrock implements the AWS Bedrock Converse Stream protocol adapter,
// including an AWS EventStream binary frame decoder.
package bedrock

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"strconv"
)

const (
	// DefaultMaxFrameBytes bounds a single EventStream frame so a corrupt or
	// malicious prelude cannot trigger an unbounded allocation.
	DefaultMaxFrameBytes uint32 = 16 << 20

	preludeLength  = 12
	minFrameLength = 16 // prelude (12) + message CRC (4)
)

// EventStream frame decoding errors. Callers can match them with errors.Is.
var (
	ErrTruncatedFrame     = errors.New("bedrock: truncated eventstream frame")
	ErrPreludeCRCMismatch = errors.New("bedrock: prelude CRC mismatch")
	ErrMessageCRCMismatch = errors.New("bedrock: message CRC mismatch")
	ErrFrameTooLarge      = errors.New("bedrock: eventstream frame exceeds maximum size")
	ErrInvalidFrame       = errors.New("bedrock: invalid eventstream frame")
	ErrInvalidHeader      = errors.New("bedrock: invalid eventstream header")
)

// Header is one EventStream message header. Value is a printable representation
// of the typed value; string headers (Type == HeaderTypeString) hold the raw
// decoded string required by Bedrock events.
type Header struct {
	Name  string
	Type  byte
	Value string
}

// EventStream header value types defined by the AWS encoding.
const (
	HeaderTypeBoolTrue  byte = 0
	HeaderTypeBoolFalse byte = 1
	HeaderTypeByte      byte = 2
	HeaderTypeShort     byte = 3
	HeaderTypeInteger   byte = 4
	HeaderTypeLong      byte = 5
	HeaderTypeByteArray byte = 6
	HeaderTypeString    byte = 7
	HeaderTypeTimestamp byte = 8
	HeaderTypeUUID      byte = 9
)

// Frame is one decoded AWS EventStream message.
type Frame struct {
	TotalLength   uint32
	HeadersLength uint32
	Headers       []Header
	Payload       []byte
}

// Header returns the first header value with the given name, or "".
func (f Frame) Header(name string) string {
	for _, header := range f.Headers {
		if header.Name == name {
			return header.Value
		}
	}
	return ""
}

// FrameReader incrementally reads AWS EventStream frames from an io.Reader.
type FrameReader struct {
	reader        *bufio.Reader
	maxFrameBytes uint32
}

// NewFrameReader returns a reader over r using DefaultMaxFrameBytes as the
// per-frame limit. A nil r yields io.EOF from Next.
func NewFrameReader(r io.Reader) *FrameReader {
	reader := &FrameReader{maxFrameBytes: DefaultMaxFrameBytes}
	if r == nil {
		return reader
	}
	if buffered, ok := r.(*bufio.Reader); ok {
		reader.reader = buffered
		return reader
	}
	reader.reader = bufio.NewReader(r)
	return reader
}

// Next reads and validates the next frame: prelude length, prelude CRC, header
// bounds, message-length limit, message CRC, and header values. It returns
// io.EOF at a clean frame boundary.
func (r *FrameReader) Next() (Frame, error) {
	if r == nil || r.reader == nil {
		return Frame{}, io.EOF
	}

	var prelude [preludeLength]byte
	n, err := io.ReadFull(r.reader, prelude[:])
	if err != nil {
		if errors.Is(err, io.EOF) && n == 0 {
			return Frame{}, io.EOF
		}
		return Frame{}, fmt.Errorf("%w: prelude: %v", ErrTruncatedFrame, err)
	}

	totalLength := binary.BigEndian.Uint32(prelude[0:4])
	headersLength := binary.BigEndian.Uint32(prelude[4:8])
	preludeCRC := binary.BigEndian.Uint32(prelude[8:12])
	if calculated := crc32.ChecksumIEEE(prelude[0:8]); calculated != preludeCRC {
		return Frame{}, fmt.Errorf(
			"%w: got %#08x want %#08x",
			ErrPreludeCRCMismatch,
			preludeCRC,
			calculated,
		)
	}

	if totalLength < minFrameLength {
		return Frame{}, fmt.Errorf(
			"%w: total length %d is smaller than %d",
			ErrInvalidFrame,
			totalLength,
			minFrameLength,
		)
	}
	if totalLength > r.maxFrameBytes {
		return Frame{}, fmt.Errorf(
			"%w: declared %d bytes exceeds limit %d",
			ErrFrameTooLarge,
			totalLength,
			r.maxFrameBytes,
		)
	}
	if headersLength > totalLength-minFrameLength {
		return Frame{}, fmt.Errorf(
			"%w: headers length %d exceeds total length %d",
			ErrInvalidFrame,
			headersLength,
			totalLength,
		)
	}

	remaining := make([]byte, totalLength-preludeLength)
	if _, err := io.ReadFull(r.reader, remaining); err != nil {
		return Frame{}, fmt.Errorf("%w: body: %v", ErrTruncatedFrame, err)
	}

	messageCRC := binary.BigEndian.Uint32(remaining[len(remaining)-4:])
	hash := crc32.NewIEEE()
	_, _ = hash.Write(prelude[:])
	_, _ = hash.Write(remaining[:len(remaining)-4])
	if calculated := hash.Sum32(); calculated != messageCRC {
		return Frame{}, fmt.Errorf(
			"%w: got %#08x want %#08x",
			ErrMessageCRCMismatch,
			messageCRC,
			calculated,
		)
	}

	headers, err := parseHeaders(remaining[:headersLength])
	if err != nil {
		return Frame{}, err
	}

	return Frame{
		TotalLength:   totalLength,
		HeadersLength: headersLength,
		Headers:       headers,
		Payload:       remaining[headersLength : len(remaining)-4],
	}, nil
}

func parseHeaders(data []byte) ([]Header, error) {
	headers := make([]Header, 0, 4)
	offset := 0
	for offset < len(data) {
		nameLength := int(data[offset])
		offset++
		if nameLength > len(data)-offset {
			return nil, fmt.Errorf(
				"%w: header name length %d exceeds remaining %d bytes",
				ErrInvalidHeader,
				nameLength,
				len(data)-offset,
			)
		}
		name := string(data[offset : offset+nameLength])
		offset += nameLength

		if offset >= len(data) {
			return nil, fmt.Errorf("%w: header %q missing value type", ErrInvalidHeader, name)
		}
		valueType := data[offset]
		offset++

		value, consumed, err := parseHeaderValue(valueType, data[offset:])
		if err != nil {
			return nil, fmt.Errorf("%w: header %q: %v", ErrInvalidHeader, name, err)
		}
		offset += consumed
		headers = append(headers, Header{Name: name, Type: valueType, Value: value})
	}
	return headers, nil
}

func parseHeaderValue(valueType byte, data []byte) (string, int, error) {
	switch valueType {
	case HeaderTypeBoolTrue:
		return "true", 0, nil
	case HeaderTypeBoolFalse:
		return "false", 0, nil
	case HeaderTypeByte:
		if len(data) < 1 {
			return "", 0, errors.New("truncated byte value")
		}
		return strconv.FormatInt(int64(int8(data[0])), 10), 1, nil
	case HeaderTypeShort:
		if len(data) < 2 {
			return "", 0, errors.New("truncated short value")
		}
		return strconv.FormatInt(int64(int16(binary.BigEndian.Uint16(data))), 10), 2, nil
	case HeaderTypeInteger:
		if len(data) < 4 {
			return "", 0, errors.New("truncated integer value")
		}
		return strconv.FormatInt(int64(int32(binary.BigEndian.Uint32(data))), 10), 4, nil
	case HeaderTypeLong:
		if len(data) < 8 {
			return "", 0, errors.New("truncated long value")
		}
		return strconv.FormatInt(int64(binary.BigEndian.Uint64(data)), 10), 8, nil
	case HeaderTypeByteArray:
		value, consumed, err := parseLengthPrefixedBytes(data)
		if err != nil {
			return "", 0, fmt.Errorf("byte array: %w", err)
		}
		return string(value), consumed, nil
	case HeaderTypeString:
		value, consumed, err := parseLengthPrefixedBytes(data)
		if err != nil {
			return "", 0, fmt.Errorf("string: %w", err)
		}
		return string(value), consumed, nil
	case HeaderTypeTimestamp:
		if len(data) < 8 {
			return "", 0, errors.New("truncated timestamp value")
		}
		return strconv.FormatInt(int64(binary.BigEndian.Uint64(data)), 10), 8, nil
	case HeaderTypeUUID:
		if len(data) < 16 {
			return "", 0, errors.New("truncated uuid value")
		}
		return hex.EncodeToString(data[:16]), 16, nil
	default:
		return "", 0, fmt.Errorf("unsupported header value type %d", valueType)
	}
}

func parseLengthPrefixedBytes(data []byte) ([]byte, int, error) {
	if len(data) < 2 {
		return nil, 0, errors.New("truncated length prefix")
	}
	length := int(binary.BigEndian.Uint16(data[:2]))
	if length > len(data)-2 {
		return nil, 0, fmt.Errorf("value length %d exceeds remaining %d bytes", length, len(data)-2)
	}
	return data[2 : 2+length], 2 + length, nil
}
