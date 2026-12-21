package store

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/hardy-one/lobehub-native/internal/domain/workspace/core"
)

func normalizeProjectBindingText(
	raw *string,
	maxLength int,
	field string,
) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return nil, nil
	}
	if utf8.RuneCountInString(trimmed) > maxLength {
		return nil, fmt.Errorf("%w: %s must be at most %d characters",
			ErrInvalidInput, field, maxLength)
	}
	return &trimmed, nil
}

func normalizeProjectBindingRole(raw *string) (*string, error) {
	return normalizeProjectBindingText(raw, core.ProjectBindingRoleMax, "role")
}

func normalizeProjectBindingResponsibility(raw *string) (*string, error) {
	return normalizeProjectBindingText(
		raw, core.ProjectBindingResponsibilityMax, "responsibility",
	)
}

func normalizeProjectBindingRolePatch(
	patch Optional[*string],
) (Optional[*string], error) {
	if !patch.Set {
		return patch, nil
	}
	normalized, err := normalizeProjectBindingRole(patch.Value)
	if err != nil {
		return Optional[*string]{}, err
	}
	return SetOptional(normalized), nil
}

func normalizeProjectBindingResponsibilityPatch(
	patch Optional[*string],
) (Optional[*string], error) {
	if !patch.Set {
		return patch, nil
	}
	normalized, err := normalizeProjectBindingResponsibility(patch.Value)
	if err != nil {
		return Optional[*string]{}, err
	}
	return SetOptional(normalized), nil
}
