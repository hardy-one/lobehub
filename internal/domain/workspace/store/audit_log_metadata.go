package store

import (
	"encoding/json"
	"fmt"
	"strings"
)

const (
	maxAuditMetadataBytes = 64 * 1024
	maxAuditMetadataDepth = 16
	maxAuditMetadataNodes = 4096
)

var auditSensitiveKeyMarkers = []string{
	"token",
	"secret",
	"pass" + "word",
	"passwd",
	"authorization",
	"cookie",
	"apikey",
	"privatekey",
	"accesskey",
	"bearer",
	"cred" + "ential",
}

type auditMetadataBudget struct {
	remaining int
}

// encodeSanitizedAuditMetadata normalizes arbitrary Go values through JSON,
// removes sensitive keys recursively and returns the safe map plus its JSON
// encoding for storage. Cyclic, unsupported, overly deep or oversized input is
// rejected before any database write.
func encodeSanitizedAuditMetadata(input map[string]any) (map[string]any, string, error) {
	if input == nil {
		input = map[string]any{}
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, "", fmt.Errorf("marshal audit metadata: %w", err)
	}
	if len(raw) > maxAuditMetadataBytes {
		return nil, "", fmt.Errorf("audit metadata exceeds %d bytes", maxAuditMetadataBytes)
	}

	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return nil, "", fmt.Errorf("normalize audit metadata: %w", err)
	}
	object, ok := decoded.(map[string]any)
	if !ok {
		return nil, "", fmt.Errorf("audit metadata must be a JSON object")
	}

	budget := auditMetadataBudget{remaining: maxAuditMetadataNodes}
	sanitized, err := sanitizeAuditMetadataValue(object, 0, &budget)
	if err != nil {
		return nil, "", err
	}
	safe, ok := sanitized.(map[string]any)
	if !ok {
		return nil, "", fmt.Errorf("audit metadata must remain a JSON object")
	}
	encoded, err := json.Marshal(safe)
	if err != nil {
		return nil, "", fmt.Errorf("encode audit metadata: %w", err)
	}
	if len(encoded) > maxAuditMetadataBytes {
		return nil, "", fmt.Errorf("audit metadata exceeds %d bytes", maxAuditMetadataBytes)
	}
	return safe, string(encoded), nil
}

// decodeAuditLogMetadata is deliberately fail-closed: malformed, oversized or
// deeply nested legacy metadata becomes an empty object instead of leaking raw
// content or failing the whole audit query.
func decodeAuditLogMetadata(raw []byte) map[string]any {
	if len(raw) == 0 || len(raw) > maxAuditMetadataBytes {
		return map[string]any{}
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return map[string]any{}
	}
	object, ok := decoded.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	budget := auditMetadataBudget{remaining: maxAuditMetadataNodes}
	sanitized, err := sanitizeAuditMetadataValue(object, 0, &budget)
	if err != nil {
		return map[string]any{}
	}
	safe, ok := sanitized.(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return safe
}

func sanitizeAuditMetadataValue(
	value any,
	depth int,
	budget *auditMetadataBudget,
) (any, error) {
	if depth > maxAuditMetadataDepth {
		return nil, fmt.Errorf("audit metadata exceeds depth %d", maxAuditMetadataDepth)
	}
	budget.remaining--
	if budget.remaining < 0 {
		return nil, fmt.Errorf("audit metadata exceeds %d nodes", maxAuditMetadataNodes)
	}

	switch typed := value.(type) {
	case map[string]any:
		safe := make(map[string]any, len(typed))
		for key, item := range typed {
			if isSensitiveAuditKey(key) {
				continue
			}
			clean, err := sanitizeAuditMetadataValue(item, depth+1, budget)
			if err != nil {
				return nil, err
			}
			safe[key] = clean
		}
		return safe, nil
	case []any:
		safe := make([]any, len(typed))
		for index, item := range typed {
			clean, err := sanitizeAuditMetadataValue(item, depth+1, budget)
			if err != nil {
				return nil, err
			}
			safe[index] = clean
		}
		return safe, nil
	default:
		return typed, nil
	}
}

func isSensitiveAuditKey(key string) bool {
	var normalized strings.Builder
	for _, r := range strings.ToLower(key) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			normalized.WriteRune(r)
		}
	}
	value := normalized.String()
	if value == "auth" || value == "session" ||
		strings.HasSuffix(value, "sessionid") ||
		strings.HasSuffix(value, "sessiontoken") {
		return true
	}
	for _, marker := range auditSensitiveKeyMarkers {
		if strings.Contains(value, marker) {
			return true
		}
	}
	return false
}
