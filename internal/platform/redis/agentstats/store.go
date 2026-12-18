package agentstats

import (
	"context"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// ProfileTTL matches PROFILE_TTL_MS = 5 * 60 * 1000 in
// apps/server/src/services/redis/agentStats.ts:9.
const ProfileTTL = 5 * time.Minute

// ProfileScope identifies one agent's profile stats in a caller's data scope
// (apps/server/src/services/redis/agentStats.ts:17).
type ProfileScope struct {
	AgentID     string
	UserID      string
	WorkspaceID string
}

// AgentProfileStatsDay mirrors AgentProfileStatsDay in
// packages/types/src/usage/usageRecord.ts:148-151.
type AgentProfileStatsDay struct {
	Date   string `json:"date"`
	Tokens int64  `json:"tokens"`
}

// AgentProfileStats mirrors AgentProfileStats in
// packages/types/src/usage/usageRecord.ts:158-173.
type AgentProfileStats struct {
	AvgTokens        *float64               `json:"avgTokens"`
	Daily            []AgentProfileStatsDay `json:"daily"`
	DeliveredTasks   int64                  `json:"deliveredTasks"`
	MedianDurationMs *float64               `json:"medianDurationMs"`
	TotalTokens      int64                  `json:"totalTokens"`
}

// ProfileKey builds `profile:v1:{userId}:{scope}:{agentId}` under scope agentStats,
// where scope is workspaceId or "personal" when empty
// (apps/server/src/modules/Redis/keys.ts:258-259, agentStats.ts:22).
func ProfileKey(scope ProfileScope) string {
	ws := scope.WorkspaceID
	if ws == "" {
		ws = "personal"
	}
	return "profile:v1:" + scope.UserID + ":" + ws + ":" + scope.AgentID
}

// Store implements the agentStats Redis domain
// (apps/server/src/services/redis/agentStats.ts:11-27).
type Store struct {
	mgr *platformredis.Manager
}

// New creates an agentStats Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// RememberProfile serves an agent's profile figures from Redis for 5 minutes.
// Without Redis, or on a Redis failure, read(ctx) answers directly; read errors are never cached
// (apps/server/src/services/redis/agentStats.ts:16-26, cache.ts:28-53).
func (s *Store) RememberProfile(
	ctx context.Context,
	scope ProfileScope,
	read func(context.Context) (AgentProfileStats, error),
) (AgentProfileStats, error) {
	return platformredis.ReadThrough(
		ctx,
		s.mgr.ServiceClient(ctx, platformredis.ScopeAgentStats),
		ProfileKey(scope),
		read,
		platformredis.ReadThroughOptions[AgentProfileStats]{
			TTL: ProfileTTL,
		},
	)
}
