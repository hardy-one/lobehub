package app

import (
	"context"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/core"
)

// ContentChunk ports apps/server/src/modules/ContentChunk/index.ts: it parses
// FILE_TYPE_CHUNKING_RULES once at construction, resolves the chunking
// services for a file type and routes default/unstructured work to the
// injected worker port. The doc2x branch remains the baseline placeholder
// (no work, move on to the next service).
type ContentChunk struct {
	rules  core.ChunkingRules
	worker ContentChunkWorker
}

// NewContentChunk constructs a ContentChunk from the
// FILE_TYPE_CHUNKING_RULES string (the baseline reads
// knowledgeEnv.FILE_TYPE_CHUNKING_RULES in its constructor) and a worker port.
// A nil worker is rejected with ErrContentChunkWorkerRequired at call time.
func NewContentChunk(rulesStr string, worker ContentChunkWorker) *ContentChunk {
	return &ContentChunk{
		rules:  core.ParseChunkingRules(rulesStr),
		worker: worker,
	}
}

// ChunkContent mirrors ContentChunk.chunkContent in
// apps/server/src/modules/ContentChunk/index.ts.
//
// The service list comes from core.ResolveChunkingServices (unknown extension
// falls back to ['default']). Each service in order:
//
//   - doc2x: placeholder, does nothing and continues to the next service;
//   - default/unstructured: runs the worker-backed default chunker and returns
//     its mapped result on success.
//
// On error: a shared limit failure (core.IsSharedLimitFailure) is rethrown
// immediately; otherwise if the failing service equals the list's last
// service value (the baseline compares `service === services.at(-1)`, not the
// loop index) it is rethrown; otherwise the next service gets its turn. If no
// service returned successfully the default chunker runs once more as the
// fallback.
func (c *ContentChunk) ChunkContent(
	ctx context.Context,
	params ChunkContentParams,
) (core.ChunkResult, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return core.ChunkResult{}, err
	}
	if c == nil || c.worker == nil {
		return core.ChunkResult{}, configError(ErrContentChunkWorkerRequired)
	}

	services := core.ResolveChunkingServices(params.FileType, c.rules)
	lastService := core.ChunkingService("")
	if len(services) > 0 {
		lastService = services[len(services)-1]
	}

	for _, service := range services {
		switch service {
		case core.ChunkingServiceDoc2x:
			// Future implementation: baseline has no doc2x work yet.
			continue
		default:
			result, err := c.chunkByDefault(ctx, params)
			if err == nil {
				return result, nil
			}
			if core.IsSharedLimitFailure(err) {
				return core.ChunkResult{}, err
			}
			if service == lastService {
				return core.ChunkResult{}, err
			}
			continue
		}
	}

	// Fallback to default chunking if no service succeeded.
	return c.chunkByDefault(ctx, params)
}

func (c *ContentChunk) chunkByDefault(
	ctx context.Context,
	params ChunkContentParams,
) (core.ChunkResult, error) {
	items, err := c.worker.ChunkContentInWorker(ctx, params.Filename, params.Content)
	if err != nil {
		return core.ChunkResult{}, err
	}
	return core.ChunkResult{Chunks: core.MapDocumentChunks(items)}, nil
}
