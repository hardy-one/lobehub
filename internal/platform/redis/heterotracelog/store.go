package heterotracelog

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/klauspost/compress/zstd"

	platformredis "github.com/hardy-one/lobehub-native/internal/platform/redis"
)

// Constants aligned with apps/server/src/services/redis/heteroTraceLog.ts:20-32.
const (
	// KeyTTL matches KEY_TTL_SECONDS = 24 * 60 * 60 (heteroTraceLog.ts:20).
	KeyTTL        = 24 * time.Hour
	keyTTLSeconds = 24 * 60 * 60
	// ReadPageSize matches READ_PAGE = 64 (heteroTraceLog.ts:26).
	ReadPageSize = 64
	// DecodeConcurrency matches DECODE_CONCURRENCY = 8 (heteroTraceLog.ts:32).
	DecodeConcurrency = 8
)

var (
	// ErrAppendUnavailable matches heteroTraceLog.ts:114.
	ErrAppendUnavailable = errors.New("Redis is unavailable to append a trace batch")
	// ErrReadUnavailable matches heteroTraceLog.ts:135.
	ErrReadUnavailable = errors.New("Redis is unavailable to read a trace log")
	// ErrDeleteUnavailable matches heteroTraceLog.ts:171.
	ErrDeleteUnavailable = errors.New("Redis is unavailable to delete a trace log")
	// ErrCorruptEntry matches heteroTraceLog.ts:87 (fixed message to avoid leaking user content).
	ErrCorruptEntry = errors.New("trace log entry is corrupt")
	// ErrTruncated indicates the list shrank while paging (concurrent finish deleted it; heteroTraceLog.ts:154-157).
	ErrTruncated = errors.New("trace log changed while it was read")
)

// Lua scripts mirrored verbatim from apps/server/src/services/redis/heteroTraceLog.ts:35-50.
var (
	appendScript = platformredis.NewScript(`
redis.call('RPUSH', KEYS[1], ARGV[2])
redis.call('EXPIRE', KEYS[1], ARGV[1])
return 1
`)

	readScript = platformredis.NewScript(`
local page = redis.call('LRANGE', KEYS[1], ARGV[1], ARGV[2])
page[#page + 1] = tostring(redis.call('LLEN', KEYS[1]))
return page
`)
)

// ReadOptions configures Read (apps/server/src/services/redis/heteroTraceLog.ts:131).
type ReadOptions struct {
	// Patient uses Manager.PatientClient(ScopeAgentTrace) — longer 4s timeout, ignores and
	// does not trip the scope's circuit breaker — for finalize reads (heteroTraceLog.ts:123-134).
	Patient bool
}

// Key builds `hetero_log:v1:{operationId}` under scope agentTrace
// (apps/server/src/modules/Redis/keys.ts:249).
func Key(operationID string) string {
	return "hetero_log:v1:" + operationID
}

var (
	codecOnce sync.Once
	zstdEnc   *zstd.Encoder
	zstdDec   *zstd.Decoder
	codecErr  error
)

func initCodecs() error {
	codecOnce.Do(func() {
		zstdEnc, codecErr = zstd.NewWriter(nil)
		if codecErr != nil {
			return
		}
		zstdDec, codecErr = zstd.NewReader(nil)
	})
	return codecErr
}

// EncodeBatch compresses a JSON array of events with zstd and encodes as standard base64,
// wire-compatible with node:zlib zstdCompress + Buffer.toString('base64')
// (apps/server/src/services/redis/heteroTraceLog.ts:75-76).
func EncodeBatch(events any) (string, error) {
	if err := initCodecs(); err != nil {
		return "", err
	}
	rawJSON, err := json.Marshal(events)
	if err != nil {
		return "", err
	}
	compressed := zstdEnc.EncodeAll(rawJSON, make([]byte, 0, len(rawJSON)))
	return base64.StdEncoding.EncodeToString(compressed), nil
}

// DecodeBatch decodes a base64+zstd trace entry into JSON event messages.
// Returns fixed ErrCorruptEntry on any decode/parse failure so conversation bytes never leak
// into error messages (apps/server/src/services/redis/heteroTraceLog.ts:79-89).
func DecodeBatch(entry string) ([]json.RawMessage, error) {
	if err := initCodecs(); err != nil {
		return nil, ErrCorruptEntry
	}
	compressed, err := base64.StdEncoding.DecodeString(entry)
	if err != nil {
		return nil, ErrCorruptEntry
	}
	decompressed, err := zstdDec.DecodeAll(compressed, nil)
	if err != nil {
		return nil, ErrCorruptEntry
	}
	var events []json.RawMessage
	if err := json.Unmarshal(decompressed, &events); err != nil {
		return nil, ErrCorruptEntry
	}
	return events, nil
}

// scrubError detaches the underlying Redis command/cause so raw base64 payloads never leak
// via error unwrapping (apps/server/src/services/redis/heteroTraceLog.ts:55-71).
func scrubError(err error) error {
	if err == nil {
		return nil
	}
	return errors.New(err.Error())
}

// Store implements the heteroTraceLog Redis domain
// (apps/server/src/services/redis/heteroTraceLog.ts:103-175).
type Store struct {
	mgr *platformredis.Manager
}

// New creates a heteroTraceLog Store.
func New(mgr *platformredis.Manager) *Store {
	return &Store{mgr: mgr}
}

// Configured reports whether Redis is enabled in this deployment
// (apps/server/src/services/redis/heteroTraceLog.ts:105).
func (s *Store) Configured() bool {
	return s.mgr.Config().Enabled()
}

// Append compresses and appends one event batch to `hetero_log:v1:{operationId}` with 24h TTL
// using the standard ServiceClient (apps/server/src/services/redis/heteroTraceLog.ts:112-118).
func (s *Store) Append(ctx context.Context, operationID string, events []json.RawMessage) error {
	return s.appendEncoded(ctx, operationID, events)
}

// AppendAny marshals any slice of event values and appends them as one compressed batch.
func (s *Store) AppendAny(ctx context.Context, operationID string, events []any) error {
	return s.appendEncoded(ctx, operationID, events)
}

func (s *Store) appendEncoded(ctx context.Context, operationID string, events any) error {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentTrace)
	if client == nil {
		return ErrAppendUnavailable
	}
	entry, err := EncodeBatch(events)
	if err != nil {
		return err
	}
	_, err = client.EvalScript(ctx, appendScript, []string{Key(operationID)}, keyTTLSeconds, entry)
	return scrubError(err)
}

// Read returns every event appended for operationID, oldest first.
// When opts.Patient is true (finalize read), uses Manager.PatientClient(ScopeAgentTrace);
// otherwise uses Manager.ServiceClient(ScopeAgentTrace)
// (apps/server/src/services/redis/heteroTraceLog.ts:131-162).
func (s *Store) Read(ctx context.Context, operationID string, opts ...ReadOptions) ([]json.RawMessage, error) {
	var opt ReadOptions
	if len(opts) > 0 {
		opt = opts[0]
	}

	var client *platformredis.ScopedClient
	if opt.Patient {
		client = s.mgr.PatientClient(ctx, platformredis.ScopeAgentTrace)
	} else {
		client = s.mgr.ServiceClient(ctx, platformredis.ScopeAgentTrace)
	}
	if client == nil {
		return nil, ErrReadUnavailable
	}

	key := Key(operationID)
	var entries []string
	var listLen int

	for start := 0; ; start += ReadPageSize {
		raw, err := client.EvalScript(ctx, readScript, []string{key}, start, start+ReadPageSize-1)
		if err != nil {
			return nil, scrubError(err)
		}
		reply, ok := raw.([]any)
		if !ok || len(reply) == 0 {
			return nil, errors.New("unexpected trace log read reply")
		}
		pageItems := reply[:len(reply)-1]
		lenVal, lErr := strconv.Atoi(fmt.Sprint(reply[len(reply)-1]))
		if lErr != nil {
			return nil, errors.New("invalid trace log length reply")
		}
		listLen = lenVal
		for _, item := range pageItems {
			entries = append(entries, fmt.Sprint(item))
		}
		if len(pageItems) < ReadPageSize {
			break
		}
	}

	// Detect concurrent deletion between pages (heteroTraceLog.ts:149-157).
	if listLen < len(entries) {
		return nil, fmt.Errorf("%w (read %d, now %d)", ErrTruncated, len(entries), listLen)
	}
	if len(entries) == 0 {
		return []json.RawMessage{}, nil
	}

	decoded := make([][]json.RawMessage, len(entries))
	sem := make(chan struct{}, DecodeConcurrency)
	var (
		wg       sync.WaitGroup
		errMu    sync.Mutex
		firstErr error
	)
	for i, entry := range entries {
		wg.Add(1)
		go func(idx int, enc string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			errMu.Lock()
			failed := firstErr != nil
			errMu.Unlock()
			if failed {
				return
			}

			batch, dErr := DecodeBatch(enc)
			if dErr != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = dErr
				}
				errMu.Unlock()
				return
			}
			decoded[idx] = batch
		}(i, entry)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}

	total := 0
	for _, b := range decoded {
		total += len(b)
	}
	flat := make([]json.RawMessage, 0, total)
	for _, b := range decoded {
		flat = append(flat, b...)
	}
	return flat, nil
}

// ReadAs reads and unmarshals all trace events for operationID into []T.
func ReadAs[T any](ctx context.Context, store *Store, operationID string, opts ...ReadOptions) ([]T, error) {
	raws, err := store.Read(ctx, operationID, opts...)
	if err != nil {
		return nil, err
	}
	out := make([]T, len(raws))
	for i, r := range raws {
		if err := json.Unmarshal(r, &out[i]); err != nil {
			return nil, ErrCorruptEntry
		}
	}
	return out, nil
}

// Remove deletes the operation's trace log using ServiceClient
// (apps/server/src/services/redis/heteroTraceLog.ts:169-174).
func (s *Store) Remove(ctx context.Context, operationID string) error {
	client := s.mgr.ServiceClient(ctx, platformredis.ScopeAgentTrace)
	if client == nil {
		return ErrDeleteUnavailable
	}
	_, err := client.Del(ctx, Key(operationID))
	return scrubError(err)
}
