package app

import "errors"

// Missing-dependency errors for the knowledge chunk orchestration. Like the
// write-flow config errors they are wrapped in an INTERNAL app error so
// callers can detect them with errors.Is.
var (
	ErrChunkFileStoreRequired     = errors.New("knowledge/app: chunk file store is required")
	ErrAsyncTaskStoreRequired     = errors.New("knowledge/app: async task store is required")
	ErrAsyncTaskTriggerRequired   = errors.New("knowledge/app: async task trigger is required")
	ErrContentChunkerRequired     = errors.New("knowledge/app: content chunker is required")
	ErrContentChunkWorkerRequired = errors.New("knowledge/app: content chunk worker is required")
)
