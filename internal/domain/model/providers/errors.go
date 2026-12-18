package providers

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Error reports a manifest parse or validation failure. File is the manifest
// filename, Key is the TOML key path when known, and Line is the TOML line when
// the parser reported one.
type Error struct {
	File string
	Key  string
	Line int
	Err  error
}

// Error implements error.
func (e *Error) Error() string {
	var b strings.Builder
	if e.File != "" {
		b.WriteString(e.File)
	}
	if e.Line > 0 {
		if b.Len() > 0 {
			b.WriteByte(':')
		}
		b.WriteString(strconv.Itoa(e.Line))
	}
	if e.Key != "" {
		if b.Len() > 0 {
			b.WriteString(": ")
		}
		b.WriteString("key ")
		b.WriteString(strconv.Quote(e.Key))
	}
	if e.Err != nil {
		if b.Len() > 0 {
			b.WriteString(": ")
		}
		b.WriteString(e.Err.Error())
	}
	return b.String()
}

// Unwrap returns the underlying cause.
func (e *Error) Unwrap() error {
	return e.Err
}

var (
	tomlLinePattern = regexp.MustCompile(`line (\d+)`)
	tomlKeyPattern  = regexp.MustCompile(`\(last key "([^"]+)"\)`)
)

func newFieldError(file, key, format string, args ...any) *Error {
	return &Error{
		File: file,
		Key:  key,
		Err:  fmt.Errorf(format, args...),
	}
}

func wrapDecodeError(file string, err error) *Error {
	out := &Error{File: file, Err: err}
	if match := tomlLinePattern.FindStringSubmatch(err.Error()); len(match) == 2 {
		if line, convErr := strconv.Atoi(match[1]); convErr == nil {
			out.Line = line
		}
	}
	if match := tomlKeyPattern.FindStringSubmatch(err.Error()); len(match) == 2 {
		out.Key = match[1]
	}
	return out
}
