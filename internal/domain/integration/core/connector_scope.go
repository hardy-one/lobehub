package core

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Tool CRUD values mirror packages/database/src/schemas/connector.ts.
const (
	ToolCRUDTypeRead   = "read"
	ToolCRUDTypeWrite  = "write"
	ToolCRUDTypeUpdate = "update"
	ToolCRUDTypeDelete = "delete"
)

// Connector tool permissions mirror ConnectorToolPermission.
const (
	ConnectorToolPermissionAuto          = "auto"
	ConnectorToolPermissionNeedsApproval = "needs_approval"
	ConnectorToolPermissionDisabled      = "disabled"
)

// Connector OAuth account statuses mirror ConnectorLinkStatus.
const (
	ConnectorLinkStatusConnected = "connected"
	ConnectorLinkStatusError     = "error"
)

const (
	// LegacyConnectorLinkID mirrors LEGACY_LINK_ID: the id of the single
	// account read from a pre-accounts `oauth2` credentials value.
	LegacyConnectorLinkID = "lnk_default"

	MaxConnectorToolNameLength = 255
	MaxConnectorDisplayLength  = 255
	MaxConnectorLinkNameLength = 64

	// MandatoryApprovalMetadataKey mirrors MANDATORY_APPROVAL_KEY.
	MandatoryApprovalMetadataKey = "mandatoryApproval"
)

// ValidateConnectorToolName enforces the varchar(255) tool_name column.
func ValidateConnectorToolName(value string) error {
	if strings.TrimSpace(value) == "" {
		return validationErr("toolName", "is required")
	}
	if len(value) > MaxConnectorToolNameLength {
		return validationErr("toolName", fmt.Sprintf("must be at most %d characters", MaxConnectorToolNameLength))
	}
	return nil
}

// ValidateConnectorToolDisplayName enforces the varchar(255) display_name column.
func ValidateConnectorToolDisplayName(value *string) error {
	if value != nil && len(*value) > MaxConnectorDisplayLength {
		return validationErr("displayName", fmt.Sprintf("must be at most %d characters", MaxConnectorDisplayLength))
	}
	return nil
}

var (
	connectorToolDeletePrefixes = []string{
		"delete", "remove", "destroy", "drop", "unlink", "uninstall", "clear", "purge",
	}
	connectorToolUpdatePrefixes = []string{
		"update", "edit", "modify", "patch", "set", "change", "rename", "move",
	}
	connectorToolReadPrefixes = []string{
		"get", "list", "read", "fetch", "search", "find", "check", "describe",
		"show", "view", "extract", "query", "count",
	}
)

// InferConnectorToolCRUDType mirrors inferCrudType in src/libs/mcp/utils.ts:
// lowercase prefix matching with priority delete > update > read > write.
func InferConnectorToolCRUDType(toolName string) string {
	name := strings.ToLower(toolName)
	for _, prefix := range connectorToolDeletePrefixes {
		if strings.HasPrefix(name, prefix) {
			return ToolCRUDTypeDelete
		}
	}
	for _, prefix := range connectorToolUpdatePrefixes {
		if strings.HasPrefix(name, prefix) {
			return ToolCRUDTypeUpdate
		}
	}
	for _, prefix := range connectorToolReadPrefixes {
		if strings.HasPrefix(name, prefix) {
			return ToolCRUDTypeRead
		}
	}
	return ToolCRUDTypeWrite
}

// ValidateConnectorToolCRUDType validates read/write/update/delete.
func ValidateConnectorToolCRUDType(value string) error {
	switch value {
	case ToolCRUDTypeRead, ToolCRUDTypeWrite, ToolCRUDTypeUpdate, ToolCRUDTypeDelete:
		return nil
	default:
		return validationErr("crudType", "must be read, write, update or delete")
	}
}

// ValidateConnectorToolPermission validates auto/needs_approval/disabled.
func ValidateConnectorToolPermission(value string) error {
	switch value {
	case ConnectorToolPermissionAuto,
		ConnectorToolPermissionNeedsApproval,
		ConnectorToolPermissionDisabled:
		return nil
	default:
		return validationErr("permission", "must be auto, needs_approval or disabled")
	}
}

// ValidateConnectorLinkStatus validates connected/error.
func ValidateConnectorLinkStatus(value string) error {
	switch value {
	case ConnectorLinkStatusConnected, ConnectorLinkStatusError:
		return nil
	default:
		return validationErr("status", "must be connected or error")
	}
}

// ValidateConnectorLinkName enforces the baseline 1–64 character account name.
func ValidateConnectorLinkName(value string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return validationErr("name", "must not be empty")
	}
	if len([]rune(trimmed)) > MaxConnectorLinkNameLength {
		return validationErr("name", fmt.Sprintf("must be at most %d characters", MaxConnectorLinkNameLength))
	}
	return nil
}

// ValidateConnectorOAuthCredentials validates the writable OAuth2 shape.
func ValidateConnectorOAuthCredentials(credentials map[string]any) error {
	if credentials == nil {
		return validationErr("credentials", "are required")
	}
	if credentials["type"] != "oauth2" {
		return validationErr("credentials", "must have type oauth2")
	}
	accessToken, ok := credentials["accessToken"].(string)
	if !ok || strings.TrimSpace(accessToken) == "" {
		return validationErr("credentials.accessToken", "is required")
	}
	if raw, ok := credentials["expiresAt"]; ok && raw != nil {
		if _, ok := numericValue(raw); !ok {
			return validationErr("credentials.expiresAt", "must be a number of milliseconds")
		}
	}
	return nil
}

// DeriveConnectorLinkDisplayName mirrors deriveLinkDisplayName:
// profile.email || profile.username || profile.name || undefined.
func DeriveConnectorLinkDisplayName(profile map[string]any) string {
	if profile == nil {
		return ""
	}
	for _, key := range []string{"email", "username", "name"} {
		if value, ok := profile[key].(string); ok && value != "" {
			return value
		}
	}
	return ""
}

// AllocateConnectorLinkName mirrors allocateLinkName: reuse the preferred name
// when free, otherwise suffix it ` (2)`, ` (3)`… within 64 characters, or fall
// back to Default / Account N.
func AllocateConnectorLinkName(existing []string, preferred string) string {
	names := make(map[string]struct{}, len(existing))
	for _, name := range existing {
		names[name] = struct{}{}
	}
	base := strings.TrimSpace(preferred)
	if runes := []rune(base); len(runes) > MaxConnectorLinkNameLength {
		base = string(runes[:MaxConnectorLinkNameLength])
	}
	if base != "" {
		if _, taken := names[base]; !taken {
			return base
		}
		for i := 2; ; i++ {
			suffix := fmt.Sprintf(" (%d)", i)
			baseRunes := []rune(base)
			limit := MaxConnectorLinkNameLength - len([]rune(suffix))
			if limit < 0 {
				limit = 0
			}
			if len(baseRunes) > limit {
				baseRunes = baseRunes[:limit]
			}
			candidate := string(baseRunes) + suffix
			if _, taken := names[candidate]; !taken {
				return candidate
			}
		}
	}
	if _, taken := names["Default"]; !taken {
		return "Default"
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("Account %d", i)
		if _, taken := names[candidate]; !taken {
			return candidate
		}
	}
}

// BaseIdentifierLockKey mirrors baseIdentifierLockKey: the advisory-lock key
// naming the scope a base connector's identifier is written to.
func BaseIdentifierLockKey(userID, workspaceID, identifier string) string {
	scopeKey := "user:" + userID
	if workspace := strings.TrimSpace(workspaceID); workspace != "" {
		scopeKey = "workspace:" + workspace
	}
	return "user_connectors:" + scopeKey + ":" + identifier
}

// WithoutEvalConnectorMarker mirrors withoutEvalConnectorMarker: strips the
// server-owned agentEval provenance from a metadata object.
func WithoutEvalConnectorMarker(metadata map[string]any) map[string]any {
	if metadata == nil {
		return nil
	}
	if _, ok := metadata["agentEval"]; !ok {
		return metadata
	}
	cleaned := make(map[string]any, len(metadata)-1)
	for key, value := range metadata {
		if key == "agentEval" {
			continue
		}
		cleaned[key] = value
	}
	return cleaned
}

// HasCallableMcpEndpoint mirrors hasCallableMcpEndpoint.
func HasCallableMcpEndpoint(mcpServerURL *string, mcpConnectionType *string) bool {
	if mcpServerURL != nil && *mcpServerURL != "" {
		return true
	}
	if mcpConnectionType == nil {
		return false
	}
	return *mcpConnectionType == ConnectorMCPConnectionTypeStdio ||
		*mcpConnectionType == ConnectorMCPConnectionTypeCloud
}

// ConnectorRankRow carries the connector fields the baseline tool-set ranking
// reads. It is populated by the store from a user_connectors row.
type ConnectorRankRow struct {
	ID                       string
	Identifier               string
	AgentID                  *string
	WorkspaceID              *string
	Visibility               string
	MountedByAgentID         string
	HasCallableEndpoint      bool
	IsEnabled                bool
	SourceType               string
	Status                   string
	CreatedAt                time.Time
	MigratedFromCustomPlugin bool
}

// ConnectorToolSetSelection pairs a row index with the tool identifier
// (tool-name prefix) the run resolves it under.
type ConnectorToolSetSelection struct {
	Index          int
	ToolIdentifier string
}

func connectorRunRank(row ConnectorRankRow, agentID, workspaceID string) (binding, rank int) {
	if agentID != "" {
		switch {
		case row.AgentID != nil && *row.AgentID == agentID:
			binding = 2
		case row.MountedByAgentID == agentID:
			binding = 1
		}
	}
	ownership := 0
	if workspaceID != "" {
		switch {
		case row.WorkspaceID != nil && *row.WorkspaceID == workspaceID &&
			row.Visibility == ConnectorVisibilityPrivate:
			ownership = 2
		case row.WorkspaceID == nil:
			ownership = 1
		}
	}
	return binding, binding*3 + ownership
}

// ConnectorRowSuffix mirrors connectorRowSuffix: eight lower-case hex
// characters of the row id.
func ConnectorRowSuffix(id string) string {
	compact := strings.ToLower(strings.ReplaceAll(id, "-", ""))
	if len(compact) > 8 {
		compact = compact[:8]
	}
	return compact
}

// IsOwnConnectorRow mirrors isOwnConnectorRow: a private row, or a personal
// row resolved in a workspace run, is named apart from its identifier.
func IsOwnConnectorRow(agentID *string, visibility string, workspaceID *string, runWorkspaceID string) bool {
	if agentID != nil {
		return false
	}
	return visibility == ConnectorVisibilityPrivate ||
		(runWorkspaceID != "" && workspaceID == nil)
}

// ConnectorShortToolIdentifier mirrors connectorShortToolIdentifier.
func ConnectorShortToolIdentifier(row ConnectorRankRow) string {
	return row.Identifier + "-" + ConnectorRowSuffix(row.ID)
}

// ConnectorToolIdentifier mirrors connectorToolIdentifier.
func ConnectorToolIdentifier(
	row ConnectorRankRow,
	runWorkspaceID string,
	reserved map[string]struct{},
) string {
	if !IsOwnConnectorRow(row.AgentID, row.Visibility, row.WorkspaceID, runWorkspaceID) {
		return row.Identifier
	}
	short := ConnectorShortToolIdentifier(row)
	if _, taken := reserved[short]; taken {
		return row.Identifier + "-" + strings.ToLower(strings.ReplaceAll(row.ID, "-", ""))
	}
	return short
}

// PickConnectorByPriority mirrors pickConnectorByPriority: at most one row per
// identifier with the highest run rank; equal ranks keep the first row.
func PickConnectorByPriority(rows []ConnectorRankRow, agentID, workspaceID string) []int {
	order := make([]string, 0, len(rows))
	best := make(map[string]int, len(rows))
	bestRank := make(map[string]int, len(rows))
	for index, row := range rows {
		_, seen := best[row.Identifier]
		_, rank := connectorRunRank(row, agentID, workspaceID)
		if !seen {
			order = append(order, row.Identifier)
			best[row.Identifier] = index
			bestRank[row.Identifier] = rank
			continue
		}
		if rank > bestRank[row.Identifier] {
			best[row.Identifier] = index
			bestRank[row.Identifier] = rank
		}
	}
	picked := make([]int, 0, len(order))
	for _, identifier := range order {
		picked = append(picked, best[identifier])
	}
	return picked
}

// PickConnectorToolSets mirrors pickConnectorToolSets.
func PickConnectorToolSets(
	rows []ConnectorRankRow,
	agentID, workspaceID string,
	reserved map[string]struct{},
) []ConnectorToolSetSelection {
	groupOrder := make([]string, 0)
	groups := make(map[string][]int)
	for index, row := range rows {
		if _, seen := groups[row.Identifier]; !seen {
			groupOrder = append(groupOrder, row.Identifier)
		}
		groups[row.Identifier] = append(groups[row.Identifier], index)
	}

	selections := make([]ConnectorToolSetSelection, 0, len(rows))
	for _, identifier := range groupOrder {
		indices := groups[identifier]
		type rankedIndex struct {
			index   int
			order   int
			binding int
			rank    int
		}
		ranked := make([]rankedIndex, 0, len(indices))
		for order, index := range indices {
			binding, rank := connectorRunRank(rows[index], agentID, workspaceID)
			ranked = append(ranked, rankedIndex{index: index, order: order, binding: binding, rank: rank})
		}
		sort.SliceStable(ranked, func(i, j int) bool {
			if ranked[i].rank != ranked[j].rank {
				return ranked[i].rank > ranked[j].rank
			}
			return ranked[i].order < ranked[j].order
		})
		kept := ranked
		if len(ranked) > 0 && ranked[0].binding > 0 {
			kept = ranked[:1]
		}
		seenPrefixes := make(map[string]struct{}, len(kept))
		for _, entry := range kept {
			toolIdentifier := ConnectorToolIdentifier(rows[entry.index], workspaceID, reserved)
			if _, taken := seenPrefixes[toolIdentifier]; taken {
				continue
			}
			seenPrefixes[toolIdentifier] = struct{}{}
			selections = append(selections, ConnectorToolSetSelection{
				Index:          entry.index,
				ToolIdentifier: toolIdentifier,
			})
		}
	}
	return selections
}

// PickConfigurableConnectorIndices mirrors pickConfigurableConnectors: callable
// MCP rows as tool sets, then every other row one per identifier by priority.
func PickConfigurableConnectorIndices(rows []ConnectorRankRow, agentID, workspaceID string) []int {
	callableRows := make([]ConnectorRankRow, 0, len(rows))
	callableIndices := make([]int, 0, len(rows))
	otherRows := make([]ConnectorRankRow, 0, len(rows))
	otherIndices := make([]int, 0, len(rows))
	for index, row := range rows {
		if row.HasCallableEndpoint {
			callableRows = append(callableRows, row)
			callableIndices = append(callableIndices, index)
		} else {
			otherRows = append(otherRows, row)
			otherIndices = append(otherIndices, index)
		}
	}
	picked := make([]int, 0, len(rows))
	for _, selection := range PickConnectorToolSets(callableRows, agentID, workspaceID, nil) {
		picked = append(picked, callableIndices[selection.Index])
	}
	for _, index := range PickConnectorByPriority(otherRows, agentID, workspaceID) {
		picked = append(picked, otherIndices[index])
	}
	return picked
}

func numericValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case uint:
		return float64(typed), true
	case uint32:
		return float64(typed), true
	case uint64:
		return float64(typed), true
	default:
		return 0, false
	}
}
