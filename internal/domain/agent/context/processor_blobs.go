package context

import "github.com/hardy-one/lobehub-native/internal/domain/agent/core/model"

// MultimodalBlobResolveProcessor resolves content-part blob references from the
// pre-supplied ResolvedBlobs map. It never performs I/O: unresolved references
// are recorded deterministically instead of being fetched.
type MultimodalBlobResolveProcessor struct{}

// Name implements Processor.
func (MultimodalBlobResolveProcessor) Name() string { return ProcessorMultimodalBlobResolve }

// Process implements Processor.
func (MultimodalBlobResolveProcessor) Process(ctx *PipelineContext) error {
	referenced := make(map[string]model.ResolvedBlob)
	unresolved := make([]string, 0)
	unresolvedSeen := make(map[string]struct{})
	resolvedCount := 0

	for messageIndex := range ctx.Messages {
		message := &ctx.Messages[messageIndex]
		for partIndex := range message.ContentParts {
			part := &message.ContentParts[partIndex]
			if part.Blob == nil || part.Blob.IsZero() {
				continue
			}
			key := part.Blob.Key()
			if blob, ok := ctx.ResolvedBlobs[key]; ok {
				referenced[key] = blob
				if blob.Resolved && blob.URL != "" {
					part.ResolvedURL = blob.URL
					resolvedCount++
					continue
				}
			}
			if part.Blob.URL != "" {
				part.ResolvedURL = part.Blob.URL
				referenced[key] = model.ResolvedBlob{
					Key:      key,
					FileID:   part.Blob.FileID,
					ID:       part.Blob.ID,
					URL:      part.Blob.URL,
					Resolved: true,
				}
				resolvedCount++
				continue
			}
			if blob, ok := referenced[key]; ok && blob.Resolved && blob.URL != "" {
				part.ResolvedURL = blob.URL
				resolvedCount++
				continue
			}
			if _, seen := unresolvedSeen[key]; !seen {
				unresolvedSeen[key] = struct{}{}
				unresolved = append(unresolved, key)
			}
		}
	}

	if len(referenced) > 0 {
		ctx.ResolvedBlobs = referenced
	} else {
		ctx.ResolvedBlobs = nil
	}
	if len(unresolved) > 0 {
		ctx.SetMetadata("unresolvedBlobKeys", unresolved)
	}
	ctx.markInjected(resolvedCount)
	return nil
}
