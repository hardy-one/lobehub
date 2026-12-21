package store

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

func normalizeWorkspacePtr(workspaceID *string) *string {
	if workspaceID == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*workspaceID)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func requireStoreDataUserID(userID string) (string, error) {
	trimmed := strings.TrimSpace(userID)
	if trimmed == "" {
		return "", fmt.Errorf("%w: user id is required", ErrDataInvalidArgument)
	}
	return trimmed, nil
}

func requireStoreDataText(value, field string) (string, error) {
	if strings.TrimSpace(value) == "" {
		return "", fmt.Errorf("%w: %s is required", ErrDataInvalidArgument, field)
	}
	return value, nil
}

func encodeJSONArg(value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode json value: %w", err)
	}
	return string(encoded), nil
}

func decodeJSONStringList(raw []byte) ([]string, error) {
	if len(raw) == 0 {
		return []string{}, nil
	}
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, fmt.Errorf("decode string list: %w", err)
	}
	if values == nil {
		values = []string{}
	}
	return values, nil
}

func decodeNullStringList(raw []byte) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	return decodeJSONStringList(raw)
}

func utcTimeValue(value time.Time) time.Time {
	return value.UTC()
}

func nullTimeValue(value *time.Time) any {
	if value == nil {
		return nil
	}
	return value.UTC()
}
