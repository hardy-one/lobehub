package store

import (
	"context"
	"fmt"
)

func mapFromAny(value any) (map[string]any, error) {
	if value == nil {
		return nil, nil
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("agency config must be a JSON object")
	}
	return object, nil
}

func collectBoundDeviceIDs(config map[string]any) []string {
	if config == nil {
		return nil
	}
	ids := make([]string, 0, 2)
	if bound, ok := config["boundDeviceId"].(string); ok && bound != "" {
		ids = append(ids, bound)
	}
	if mapValue, ok := config["workingDirByDevice"].(map[string]any); ok {
		for deviceID, cwd := range mapValue {
			if cwd == nil {
				continue
			}
			ids = append(ids, deviceID)
		}
	}
	return ids
}

func validExecutionTarget(value any) bool {
	switch value {
	case "auto", "device", "none", "sandbox":
		return true
	default:
		return false
	}
}

// sanitizeAgencyConfigsForWorkspace mirrors
// packages/database/src/utils/agencyConfigDevices.ts: drop device references
// that are not enrolled in the target workspace and downgrade fixed device
// targets that can no longer resolve.
func sanitizeAgencyConfigsForWorkspace(
	ctx context.Context,
	tx dbTX,
	workspaceID string,
	configs []any,
	viewerUserID string,
) ([]any, error) {
	objects := make([]map[string]any, len(configs))
	candidateSet := make(map[string]struct{})
	for index, raw := range configs {
		object, err := mapFromAny(raw)
		if err != nil {
			return nil, invalidInputError("sanitize agency config", err.Error())
		}
		objects[index] = object
		for _, id := range collectBoundDeviceIDs(object) {
			candidateSet[id] = struct{}{}
		}
	}

	allowed := make(map[string]struct{}, len(candidateSet))
	publicDevices := make(map[string]struct{})
	if len(candidateSet) > 0 {
		candidates := make([]string, 0, len(candidateSet))
		for id := range candidateSet {
			candidates = append(candidates, id)
		}
		b := &queryBuilder{}
		conditions := []string{
			"workspace_id = " + b.add(workspaceID),
			addInClause(b, "device_id", candidates),
		}
		rows, err := tx.QueryContext(ctx,
			"SELECT device_id, user_id, visibility FROM devices WHERE "+joinAnd(conditions),
			b.args...)
		if err != nil {
			return nil, mapDBError("sanitize agency config", ctx, err)
		}
		defer rows.Close()
		for rows.Next() {
			var deviceID, ownerID, visibility string
			if err := rows.Scan(&deviceID, &ownerID, &visibility); err != nil {
				return nil, mapDBError("sanitize agency config", ctx, err)
			}
			if viewerUserID != "" && visibility != "public" && ownerID != viewerUserID {
				continue
			}
			allowed[deviceID] = struct{}{}
			if visibility == "public" {
				publicDevices[deviceID] = struct{}{}
			}
		}
		if err := rows.Err(); err != nil {
			return nil, mapDBError("sanitize agency config", ctx, err)
		}
	}

	result := make([]any, len(configs))
	for index, object := range objects {
		if object == nil {
			result[index] = nil
			continue
		}
		cleaned := cloneJSONObject(object)
		candidates := collectBoundDeviceIDs(cleaned)
		if len(candidates) > 0 {
			if bound, ok := cleaned["boundDeviceId"].(string); ok && bound != "" {
				if _, ok := allowed[bound]; !ok {
					delete(cleaned, "boundDeviceId")
				}
			}
			if working, ok := cleaned["workingDirByDevice"].(map[string]any); ok {
				filtered := make(map[string]any, len(working))
				for deviceID, cwd := range working {
					if _, ok := allowed[deviceID]; !ok {
						continue
					}
					if _, ok := cwd.(string); !ok {
						continue
					}
					filtered[deviceID] = cwd
				}
				if len(filtered) == 0 {
					delete(cleaned, "workingDirByDevice")
				} else {
					cleaned["workingDirByDevice"] = filtered
				}
			}
			if cleaned["executionTargetSelectionPolicy"] == "fixed" &&
				cleaned["executionTarget"] == "device" {
				bound, ok := cleaned["boundDeviceId"].(string)
				if _, allowedBound := allowed[bound]; !ok || !allowedBound {
					cleaned["executionTargetSelectionPolicy"] = "member"
				}
			}
		}
		if cleaned["executionTargetSelectionPolicy"] == "fixed" {
			if !validExecutionTarget(cleaned["executionTarget"]) {
				cleaned["executionTargetSelectionPolicy"] = "member"
			}
		}
		if cleaned["executionTargetSelectionPolicy"] == "fixed" &&
			cleaned["executionTarget"] == "device" {
			bound, ok := cleaned["boundDeviceId"].(string)
			if !ok {
				cleaned["executionTargetSelectionPolicy"] = "member"
			} else if _, public := publicDevices[bound]; !public {
				cleaned["executionTargetSelectionPolicy"] = "member"
			}
		}
		result[index] = cleaned
	}
	return result, nil
}

func cloneJSONObject(source map[string]any) map[string]any {
	cloned := make(map[string]any, len(source))
	for key, value := range source {
		if nested, ok := value.(map[string]any); ok {
			cloned[key] = cloneJSONObject(nested)
			continue
		}
		cloned[key] = value
	}
	return cloned
}

func joinAnd(conditions []string) string {
	joined := ""
	for index, condition := range conditions {
		if index > 0 {
			joined += " AND "
		}
		joined += condition
	}
	return joined
}

// SanitizeAgencyConfig runs the workspace device-binding sanitation for a
// single agent configuration (used by DuplicateAgent before inserting a copy).
// Outside workspace scope the value is returned unchanged.
func (s *AgentStore) SanitizeAgencyConfig(ctx context.Context, value any) (any, error) {
	if err := s.requireReady("sanitize agency config", ctx); err != nil {
		return nil, err
	}
	if s.workspaceID == "" || value == nil {
		return value, nil
	}
	cleaned, err := sanitizeAgencyConfigsForWorkspace(
		ctx, s.db, s.workspaceID, []any{value}, s.userID,
	)
	if err != nil {
		return nil, err
	}
	return cleaned[0], nil
}
