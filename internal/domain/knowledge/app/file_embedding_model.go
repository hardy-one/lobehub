package app

import (
	"context"
	"strings"
)

// FileEmbeddingModelDependencies are the two I/O ports used by
// ResolveFileEmbeddingModel. KnowledgeBaseSearchService supplies them from its
// configuration.
type FileEmbeddingModelDependencies struct {
	UserSettings          UserSettingsReader
	DeploymentFilesConfig DeploymentFilesConfigReader
}

// ResolveFileEmbeddingModel mirrors resolveFileEmbeddingModel in
// apps/server/src/services/knowledgeBase/fileEmbeddingModel.ts:12-38.
//
// Precedence:
//  1. Personal scope (workspaceID blank after TrimSpace, matching
//     normalizeWorkspaceId) with a complete `systemAgent.fileEmbedding` pick
//     (`model` and `provider` both non-empty) returns the pick without reading
//     the deployment config.
//  2. Otherwise the deployment default `embeddingModel` from
//     getServerDefaultFilesConfig() is returned when present.
//  3. A missing deployment embedding entry falls back to
//     DEFAULT_FILE_EMBEDDING_MODEL_ITEM (text-embedding-3-small / openai).
//
// Workspace scope always skips the per-user setting so every team member using
// the shared vector index resolves the same deployment default. A partial pick
// (missing model or provider) also falls through to the deployment default.
// Port errors (settings read, deployment config parse) propagate unchanged.
func ResolveFileEmbeddingModel(
	ctx context.Context,
	deps FileEmbeddingModelDependencies,
	userID string,
	workspaceID string,
) (FilesConfigItem, error) {
	ctx = normalizeContext(ctx)
	if err := ctx.Err(); err != nil {
		return FilesConfigItem{}, err
	}

	// normalizeWorkspaceId treats blank/whitespace-only as personal scope.
	if strings.TrimSpace(workspaceID) == "" {
		if deps.UserSettings == nil {
			return FilesConfigItem{}, configError(ErrUserSettingsReaderRequired)
		}
		settings, err := deps.UserSettings.GetUserSettings(ctx, userID)
		if err != nil {
			return FilesConfigItem{}, err
		}
		if err := ctx.Err(); err != nil {
			return FilesConfigItem{}, err
		}
		if settings != nil && settings.SystemAgent != nil {
			if picked := settings.SystemAgent.FileEmbedding; picked != nil &&
				picked.Model != "" && picked.Provider != "" {
				return *picked, nil
			}
		}
	}

	if deps.DeploymentFilesConfig == nil {
		return FilesConfigItem{}, configError(ErrDeploymentFilesConfigReaderRequired)
	}
	config, err := deps.DeploymentFilesConfig.GetServerDefaultFilesConfig(ctx)
	if err != nil {
		return FilesConfigItem{}, err
	}
	if err := ctx.Err(); err != nil {
		return FilesConfigItem{}, err
	}
	if config != nil && config.EmbeddingModel != nil {
		return *config.EmbeddingModel, nil
	}
	return DefaultFileEmbeddingModelItem, nil
}

// ResolveFileEmbeddingModel mirrors the per-service call of the baseline
// resolver with this service's injected ports. The userID/workspaceID
// arguments are explicit so callers can resolve for any scope, matching the
// baseline resolveFileEmbeddingModel(db, userId, workspaceId) call signature.
func (s *KnowledgeBaseSearchService) ResolveFileEmbeddingModel(
	ctx context.Context,
	userID string,
	workspaceID string,
) (FilesConfigItem, error) {
	if s == nil {
		return FilesConfigItem{}, configError(ErrSearchServiceRequired)
	}
	return ResolveFileEmbeddingModel(ctx, FileEmbeddingModelDependencies{
		UserSettings:          s.userSettings,
		DeploymentFilesConfig: s.deploymentFilesConfig,
	}, userID, workspaceID)
}
