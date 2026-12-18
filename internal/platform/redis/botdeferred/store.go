package botdeferred

import (
	"context"
	"strconv"
	"time"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// ReplayCountTTL matches REPLAY_COUNT_TTL_SECONDS = 30 * 60 in apps/server/src/services/redis/botDeferred.ts.
const ReplayCountTTL = 30 * time.Minute

// Key builds `replays:v1:{applicationId}:{threadId}:{messageId}` under scope botDeferred.
func Key(applicationID, threadID, messageID string) string {
	return "replays:v1:" + applicationID + ":" + threadID + ":" + messageID
}

// Store implements the botDeferred Redis domain (apps/server/src/services/redis/botDeferred.ts).
type Store struct {
	mgr *platformredis.Manager
}

// New creates a botDeferred Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// ReplayCounts returns one replay count per messageID (0 when never replayed).
// Returns ([]int64{}, true) for empty input; (nil, false) when Redis is unavailable or fails.
func (s *Store) ReplayCounts(ctx context.Context, applicationID, threadID string, messageIDs []string) ([]int64, bool) {
	if len(messageIDs) == 0 {
		return []int64{}, true
	}
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeBotDeferred)
	if client == nil {
		return nil, false
	}

	keys := make([]string, len(messageIDs))
	for i, id := range messageIDs {
		keys[i] = Key(applicationID, threadID, id)
	}

	values, err := client.MGet(ctx, keys...)
	if err != nil {
		return nil, false
	}

	out := make([]int64, len(messageIDs))
	for i := range messageIDs {
		if i < len(values) && values[i] != nil {
			if n, pErr := strconv.ParseInt(*values[i], 10, 64); pErr == nil {
				out[i] = n
			}
		}
	}
	return out, true
}

// CountReplays increments the replay counter for each messageID and refreshes the 30m TTL.
func (s *Store) CountReplays(ctx context.Context, applicationID, threadID string, messageIDs []string) {
	s.adjust(ctx, applicationID, threadID, messageIDs, true)
}

// RefundReplays decrements the replay counter for each messageID and refreshes the 30m TTL.
func (s *Store) RefundReplays(ctx context.Context, applicationID, threadID string, messageIDs []string) {
	s.adjust(ctx, applicationID, threadID, messageIDs, false)
}

func (s *Store) adjust(ctx context.Context, applicationID, threadID string, messageIDs []string, incr bool) {
	if len(messageIDs) == 0 {
		return
	}
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeBotDeferred)
	if client == nil {
		return
	}

	pipe := client.Pipeline()
	for _, id := range messageIDs {
		key := Key(applicationID, threadID, id)
		if incr {
			pipe.Incr(ctx, key)
		} else {
			pipe.Decr(ctx, key)
		}
		pipe.Expire(ctx, key, ReplayCountTTL)
	}
	_, _ = pipe.Exec(ctx)
}
