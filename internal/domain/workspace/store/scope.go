package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// resolveScopedWorkspace applies the optional WorkspaceID pin shared by the
// team, user-settings, and invitation stores. An empty target uses the pin; a
// conflicting target reports ErrScopeMismatch; and an absent workspace id
// without a pin is rejected as invalid input.
func resolveScopedWorkspace(pinned, workspaceID string) (string, error) {
	target := strings.TrimSpace(workspaceID)
	if pinned != "" {
		if target != "" && target != pinned {
			return "", ErrScopeMismatch
		}
		return pinned, nil
	}
	if target == "" {
		return "", fmt.Errorf("%w: workspace id is required", ErrInvalidInput)
	}
	return target, nil
}

// authorizeError preserves typed permission errors and converts any other
// authorization query failure into the store's typed database error.
func authorizeError(op string, ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrPermissionDenied) {
		return err
	}
	return mapDBError(op, ctx, err)
}
