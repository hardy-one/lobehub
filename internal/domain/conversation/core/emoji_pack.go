package core

import (
	"strings"
)

const (
	// EmojiPackTitleMaxLength caps an emoji pack title in UTF-16 code units.
	EmojiPackTitleMaxLength = 64
	// EmojiNameMaxLength caps a custom emoji shortcode in UTF-16 code units.
	EmojiNameMaxLength = 64
	// EmojiListMaxItems caps keywords/bound emojis per custom emoji.
	EmojiListMaxItems = 64
	// EmojiKeywordMaxLength caps one keyword/bound emoji entry.
	EmojiKeywordMaxLength = 64
	// EmojiBatchMaxItems caps one CreateCustomEmojiBatch request.
	EmojiBatchMaxItems = 120
)

// NormalizeEmojiPackTitle trims and validates an emoji pack title.
func NormalizeEmojiPackTitle(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || utf16Length(trimmed) > EmojiPackTitleMaxLength {
		return "", false
	}
	return trimmed, true
}

// NormalizeEmojiName trims and validates a custom emoji shortcode. Shortcodes
// are non-empty, at most 64 UTF-16 code units, and contain no colon or
// whitespace (the token form is <:name:emj_xxx>).
func NormalizeEmojiName(value string) (string, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || utf16Length(trimmed) > EmojiNameMaxLength {
		return "", false
	}
	if strings.Contains(trimmed, ":") {
		return "", false
	}
	if strings.IndexFunc(trimmed, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' }) >= 0 {
		return "", false
	}
	return trimmed, true
}

// NormalizeEmojiStringList trims/deduplicates list entries and validates count
// and per-entry length.
func NormalizeEmojiStringList(values []string) ([]string, bool) {
	if len(values) == 0 {
		return []string{}, true
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, raw := range values {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || utf16Length(trimmed) > EmojiKeywordMaxLength {
			return nil, false
		}
		if _, duplicate := seen[trimmed]; duplicate {
			continue
		}
		seen[trimmed] = struct{}{}
		out = append(out, trimmed)
	}
	if len(out) > EmojiListMaxItems {
		return nil, false
	}
	return out, true
}
