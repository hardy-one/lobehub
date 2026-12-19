package core

import "strings"

// MessageRole mirrors CreateMessageRoleType in
// packages/types/src/message/ui/params.ts plus the legacy 'system' role
// accepted by NewMessage in packages/types/src/message/db/params.ts. The
// database column is plain varchar; validation here keeps native writes inside
// the baseline TypeScript union.
type MessageRole string

const (
	MessageRoleUser         MessageRole = "user"
	MessageRoleSystem       MessageRole = "system"
	MessageRoleAssistant    MessageRole = "assistant"
	MessageRoleTool         MessageRole = "tool"
	MessageRoleTask         MessageRole = "task"
	MessageRoleSupervisor   MessageRole = "supervisor"
	MessageRoleVerify       MessageRole = "verify"
	MessageRoleTaskCallback MessageRole = "taskCallback"
)

var validMessageRoles = map[MessageRole]struct{}{
	MessageRoleUser:         {},
	MessageRoleSystem:       {},
	MessageRoleAssistant:    {},
	MessageRoleTool:         {},
	MessageRoleTask:         {},
	MessageRoleSupervisor:   {},
	MessageRoleVerify:       {},
	MessageRoleTaskCallback: {},
}

// IsValidMessageRole reports whether value is one of the baseline message
// role values.
func IsValidMessageRole(value string) bool {
	_, ok := validMessageRoles[MessageRole(value)]
	return ok
}

const (
	nulByte      = byte(0)
	hexDigitBase = 16
)

func hexValue(value byte) (byte, bool) {
	switch {
	case value >= '0' && value <= '9':
		return value - '0', true
	case value >= 'a' && value <= 'f':
		return value - 'a' + 10, true
	case value >= 'A' && value <= 'F':
		return value - 'A' + 10, true
	default:
		return 0, false
	}
}

// SanitizeNullBytes mirrors packages/utils/src/sanitizeNullBytes.ts for a
// string value: a NUL followed by two hex digits is a double-decoding artifact
// and is folded back into the represented character; remaining NUL bytes are
// removed. PostgreSQL cannot store U+0000 in text columns.
func SanitizeNullBytes(value string) string {
	if !strings.ContainsRune(value, rune(nulByte)) {
		return value
	}
	var builder strings.Builder
	builder.Grow(len(value))
	for index := 0; index < len(value); index++ {
		current := value[index]
		if current != nulByte {
			builder.WriteByte(current)
			continue
		}
		if index+2 < len(value) {
			high, highOK := hexValue(value[index+1])
			low, lowOK := hexValue(value[index+2])
			if highOK && lowOK {
				builder.WriteRune(rune(high*hexDigitBase + low))
				index += 2
				continue
			}
		}
		// Drop a bare NUL byte.
	}
	return builder.String()
}

// PrepareCreateMessageUsage mirrors MessageModel.create's build path: the
// legacy metadata.usage is promoted into the dedicated usage column when no
// top-level usage is provided, and the metadata copy never carries the usage
// key. A nil metadata stays nil (SQL NULL); a non-nil map yields a non-nil map
// even when only usage was present. Inputs are never mutated.
func PrepareCreateMessageUsage(usage, metadata map[string]any) (map[string]any, map[string]any) {
	if metadata == nil {
		return nil, usage
	}
	cleaned := make(map[string]any, len(metadata))
	for key, value := range metadata {
		if key == "usage" {
			continue
		}
		cleaned[key] = value
	}
	if usage != nil {
		return cleaned, usage
	}
	if legacy, ok := metadata["usage"].(map[string]any); ok {
		return cleaned, legacy
	}
	return cleaned, nil
}

// MergeMessageMetadata mirrors merge() from packages/const/src/utils/merge.ts
// as used by MessageModel.update/updateMetadata: nested maps merge deeply,
// arrays and non-map values replace the stored value, and existing keys not in
// the patch stay intact. Neither input is mutated.
func MergeMessageMetadata(existing, patch map[string]any) map[string]any {
	merged := make(map[string]any, len(existing)+len(patch))
	for key, value := range existing {
		merged[key] = value
	}
	for key, value := range patch {
		if patchMap, ok := value.(map[string]any); ok {
			if existingMap, ok := merged[key].(map[string]any); ok {
				merged[key] = MergeMessageMetadata(existingMap, patchMap)
				continue
			}
			// Merge into a fresh object so the patch input is not shared.
			merged[key] = copyMessageMetadataValue(patchMap)
			continue
		}
		merged[key] = copyMessageMetadataValue(value)
	}
	return merged
}

func copyMessageMetadataValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		copied := make(map[string]any, len(typed))
		for key, item := range typed {
			copied[key] = copyMessageMetadataValue(item)
		}
		return copied
	case []any:
		copied := make([]any, len(typed))
		for index, item := range typed {
			copied[index] = copyMessageMetadataValue(item)
		}
		return copied
	default:
		return value
	}
}

// MergeMessageMetadataWithUsage mirrors the metadata+usage handling shared by
// MessageModel.update and MessageModel.updateMetadata:
//
//   - metadata.usage is stripped from the metadata patch;
//   - an explicit non-nil usage wins, otherwise metadata.usage is promoted to
//     the dedicated usage column;
//   - existing metadata is deep-merged with the remaining patch;
//   - when a usage is written, metadata.usage is removed from the merged map
//     (legacy rows never keep a stale copy).
//
// Returned usage is nil when no usage was provided. Inputs are never mutated.
func MergeMessageMetadataWithUsage(
	existing, patch, explicitUsage map[string]any,
) (map[string]any, map[string]any) {
	var (
		legacyUsage map[string]any
		hasLegacy   bool
	)
	metadataPatch := patch
	if patch != nil {
		if candidate, ok := patch["usage"]; ok {
			legacyUsage, hasLegacy = candidate.(map[string]any)
			metadataPatch = make(map[string]any, len(patch))
			for key, value := range patch {
				if key == "usage" {
					continue
				}
				metadataPatch[key] = value
			}
		}
	}
	usageToWrite := explicitUsage
	if usageToWrite == nil && hasLegacy {
		usageToWrite = legacyUsage
	}
	merged := MergeMessageMetadata(existing, metadataPatch)
	if usageToWrite != nil {
		delete(merged, "usage")
	}
	return merged, usageToWrite
}

// ExtractMessageToolCallIDs returns the tool call ids carried by a decoded
// messages.tools JSON value (an array of ChatToolPayload objects with an `id`
// field), matching MessageModel's delete/soft-delete tool companion lookup.
func ExtractMessageToolCallIDs(tools any) []string {
	items, ok := tools.([]any)
	if !ok {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	ids := make([]string, 0, len(items))
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id, ok := object["id"].(string)
		if !ok || id == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}
