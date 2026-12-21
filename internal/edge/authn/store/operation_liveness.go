package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/hardy-one/lobehub-native/internal/edge/authn"
	"github.com/hardy-one/lobehub-native/internal/kernel"
)

// OperationLivenessStore implements authn.OperationLivenessPort against
// public.agent_operations. It verifies the operation row still exists, is
// running, and belongs to a principal in a live scope.
type OperationLivenessStore struct {
	db *sql.DB
}

// NewOperationLivenessStore creates a liveness store over db.
func NewOperationLivenessStore(db *sql.DB) (*OperationLivenessStore, error) {
	if db == nil {
		return nil, errors.New("authn store: operation liveness database is required")
	}
	return &OperationLivenessStore{db: db}, nil
}

// ResolveActiveHeteroOperation re-checks run liveness for an operation token.
// The capability itself is already validated against the signed token by
// HeteroOperationResult.AuthorizeRoute; this port confirms the operation is
// still running and resolves its owner/workspace.
func (s *OperationLivenessStore) ResolveActiveHeteroOperation(
	ctx context.Context,
	operationID string,
	capability kernel.HeteroOperationCapability,
) (*authn.HeteroOperationPrincipal, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("authn store: operation liveness database is not configured")
	}
	operationID = strings.TrimSpace(operationID)
	if operationID == "" {
		return nil, errors.New("authn store: operation id is required")
	}
	if !capability.IsValid() {
		return nil, fmt.Errorf("authn store: unsupported operation capability %q", capability)
	}
	var userID, status string
	var workspaceID sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT user_id, workspace_id, status
		FROM agent_operations WHERE id = $1`, operationID,
	).Scan(&userID, &workspaceID, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("operation not found")
	}
	if err != nil {
		return nil, err
	}
	if status != "running" {
		return nil, fmt.Errorf("operation has already ended (status=%s)", status)
	}
	return &authn.HeteroOperationPrincipal{
		UserID:      userID,
		WorkspaceID: workspaceID.String,
		OperationID: operationID,
	}, nil
}

var _ authn.OperationLivenessPort = (*OperationLivenessStore)(nil)
