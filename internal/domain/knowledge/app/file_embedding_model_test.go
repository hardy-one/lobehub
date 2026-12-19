package app_test

import (
	"context"
	"errors"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/knowledge/app"
)

func TestResolveFileEmbeddingModelPersonalPickOverridesDeployment(t *testing.T) {
	env := newSearchEnv("user-1", "")
	env.userSettings.result = &app.UserSettings{
		SystemAgent: &app.UserSystemAgentSettings{
			FileEmbedding: &app.FilesConfigItem{
				Model:    "text-embedding-3-large",
				Provider: "azure",
			},
		},
	}
	env.deployment.err = errors.New("Invalid environment variable format.")

	got, err := app.ResolveFileEmbeddingModel(context.Background(), app.FileEmbeddingModelDependencies{
		UserSettings:          env.userSettings,
		DeploymentFilesConfig: env.deployment,
	}, "user-1", "")
	requireNoError(t, err)
	if got != (app.FilesConfigItem{Model: "text-embedding-3-large", Provider: "azure"}) {
		t.Fatalf("resolved model = %#v", got)
	}
	if len(env.userSettings.calls) != 1 || env.userSettings.calls[0] != "user-1" {
		t.Fatalf("user settings calls = %#v", env.userSettings.calls)
	}
	if env.deployment.calls != 0 {
		t.Fatalf("deployment config calls = %d, want 0", env.deployment.calls)
	}
}

func TestResolveFileEmbeddingModelDeploymentDefaultFallbacks(t *testing.T) {
	cases := []struct {
		name     string
		settings *app.UserSettings
	}{
		{
			name: "other systemAgent keys only",
			settings: &app.UserSettings{SystemAgent: &app.UserSystemAgentSettings{
				FileEmbedding: nil,
			}},
		},
		{
			name: "half-set pick missing provider",
			settings: &app.UserSettings{SystemAgent: &app.UserSystemAgentSettings{
				FileEmbedding: &app.FilesConfigItem{Model: "text-embedding-3-large"},
			}},
		},
		{
			name: "half-set pick missing model",
			settings: &app.UserSettings{SystemAgent: &app.UserSystemAgentSettings{
				FileEmbedding: &app.FilesConfigItem{Provider: "azure"},
			}},
		},
		{
			name:     "missing settings row",
			settings: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newSearchEnv("user-1", "")
			env.userSettings.result = tc.settings

			got, err := env.service("user-1", "").ResolveFileEmbeddingModel(
				context.Background(),
				"user-1",
				"",
			)
			requireNoError(t, err)
			if got != (app.FilesConfigItem{Model: "bge-m3", Provider: "ollama"}) {
				t.Fatalf("resolved model = %#v", got)
			}
			if len(env.userSettings.calls) != 1 || env.userSettings.calls[0] != "user-1" {
				t.Fatalf("user settings calls = %#v", env.userSettings.calls)
			}
			if env.deployment.calls != 1 {
				t.Fatalf("deployment config calls = %d, want 1", env.deployment.calls)
			}
		})
	}
}

func TestResolveFileEmbeddingModelWorkspaceUsesDeploymentForEveryMember(t *testing.T) {
	env := newSearchEnv("uploader", "")
	env.userSettings.result = &app.UserSettings{
		SystemAgent: &app.UserSystemAgentSettings{
			FileEmbedding: &app.FilesConfigItem{Model: "text-embedding-3-large", Provider: "azure"},
		},
	}
	service := env.service("uploader", "workspace-1")

	first, err := service.ResolveFileEmbeddingModel(context.Background(), "uploader", "workspace-1")
	requireNoError(t, err)
	second, err := service.ResolveFileEmbeddingModel(context.Background(), "searcher", "workspace-1")
	requireNoError(t, err)

	want := app.FilesConfigItem{Model: "bge-m3", Provider: "ollama"}
	if first != want || second != want {
		t.Fatalf("workspace resolved models = %#v, %#v; want %#v", first, second, want)
	}
	if len(env.userSettings.calls) != 0 {
		t.Fatalf("workspace resolver read user settings: %#v", env.userSettings.calls)
	}
	if env.deployment.calls != 2 {
		t.Fatalf("deployment config calls = %d, want 2", env.deployment.calls)
	}

	// Blank/whitespace-only workspace is normalized to personal scope.
	freshUserSettings := env.userSettings
	freshUserSettings.calls = nil
	freshUserSettings.result = &app.UserSettings{
		SystemAgent: &app.UserSystemAgentSettings{
			FileEmbedding: &app.FilesConfigItem{Model: "text-embedding-3-small", Provider: "openai"},
		},
	}
	picked, err := service.ResolveFileEmbeddingModel(context.Background(), "uploader", "   ")
	requireNoError(t, err)
	if picked != (app.FilesConfigItem{Model: "text-embedding-3-small", Provider: "openai"}) {
		t.Fatalf("whitespace workspace resolved = %#v", picked)
	}
	if len(freshUserSettings.calls) != 1 {
		t.Fatalf("blank workspace user settings calls = %#v", freshUserSettings.calls)
	}
}

func TestResolveFileEmbeddingModelMissingDeploymentEntryFallsBackToCodeDefault(t *testing.T) {
	env := newSearchEnv("user-1", "")
	env.deployment.result = &app.FilesConfig{EmbeddingModel: nil}

	got, err := app.ResolveFileEmbeddingModel(context.Background(), app.FileEmbeddingModelDependencies{
		UserSettings:          env.userSettings,
		DeploymentFilesConfig: env.deployment,
	}, "user-1", "")
	requireNoError(t, err)
	if got != app.DefaultFileEmbeddingModelItem {
		t.Fatalf("resolved model = %#v, want %#v", got, app.DefaultFileEmbeddingModelItem)
	}
	if got.Model != "text-embedding-3-small" || got.Provider != "openai" {
		t.Fatalf("code default = %#v", got)
	}

	env.deployment.result = nil
	got, err = app.ResolveFileEmbeddingModel(context.Background(), app.FileEmbeddingModelDependencies{
		UserSettings:          env.userSettings,
		DeploymentFilesConfig: env.deployment,
	}, "user-1", "")
	requireNoError(t, err)
	if got != app.DefaultFileEmbeddingModelItem {
		t.Fatalf("nil deployment config resolved = %#v", got)
	}
}

func TestResolveFileEmbeddingModelErrorsPropagate(t *testing.T) {
	t.Run("deployment config parse error when nothing is picked", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		deploymentErr := errors.New("Invalid environment variable format.")
		env.deployment.err = deploymentErr

		_, err := app.ResolveFileEmbeddingModel(context.Background(), app.FileEmbeddingModelDependencies{
			UserSettings:          env.userSettings,
			DeploymentFilesConfig: env.deployment,
		}, "user-1", "")
		if !errors.Is(err, deploymentErr) {
			t.Fatalf("error = %v, want %v", err, deploymentErr)
		}
	})

	t.Run("deployment config error for workspace scope", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		deploymentErr := errors.New("invalid DEFAULT_FILES_CONFIG")
		env.deployment.err = deploymentErr
		env.userSettings.result = &app.UserSettings{
			SystemAgent: &app.UserSystemAgentSettings{
				FileEmbedding: &app.FilesConfigItem{Model: "picked", Provider: "picked"},
			},
		}

		_, err := app.ResolveFileEmbeddingModel(context.Background(), app.FileEmbeddingModelDependencies{
			UserSettings:          env.userSettings,
			DeploymentFilesConfig: env.deployment,
		}, "user-1", "workspace-1")
		if !errors.Is(err, deploymentErr) {
			t.Fatalf("error = %v, want %v", err, deploymentErr)
		}
		if len(env.userSettings.calls) != 0 {
			t.Fatalf("workspace read user settings: %#v", env.userSettings.calls)
		}
	})

	t.Run("user settings read error propagates before deployment read", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		settingsErr := errors.New("settings db down")
		env.userSettings.err = settingsErr

		_, err := app.ResolveFileEmbeddingModel(context.Background(), app.FileEmbeddingModelDependencies{
			UserSettings:          env.userSettings,
			DeploymentFilesConfig: env.deployment,
		}, "user-1", "")
		if !errors.Is(err, settingsErr) {
			t.Fatalf("error = %v, want %v", err, settingsErr)
		}
		if env.deployment.calls != 0 {
			t.Fatalf("deployment calls = %d, want 0", env.deployment.calls)
		}
	})
}

func TestResolveFileEmbeddingModelConfigErrorsAndCancel(t *testing.T) {
	t.Run("missing user settings port", func(t *testing.T) {
		_, err := app.ResolveFileEmbeddingModel(context.Background(), app.FileEmbeddingModelDependencies{}, "user-1", "")
		assertSearchErrorsIs(t, err, app.ErrUserSettingsReaderRequired)
		requireErrorKind(t, err, app.ErrorKindInternal)
	})

	t.Run("missing deployment port when fallback needed", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		_, err := app.ResolveFileEmbeddingModel(context.Background(), app.FileEmbeddingModelDependencies{
			UserSettings: env.userSettings,
		}, "user-1", "")
		assertSearchErrorsIs(t, err, app.ErrDeploymentFilesConfigReaderRequired)
		requireErrorKind(t, err, app.ErrorKindInternal)
	})

	t.Run("missing deployment port is irrelevant when user pick wins", func(t *testing.T) {
		env := newSearchEnv("user-1", "")
		env.userSettings.result = &app.UserSettings{
			SystemAgent: &app.UserSystemAgentSettings{
				FileEmbedding: &app.FilesConfigItem{Model: "m", Provider: "p"},
			},
		}
		got, err := app.ResolveFileEmbeddingModel(context.Background(), app.FileEmbeddingModelDependencies{
			UserSettings: env.userSettings,
		}, "user-1", "")
		requireNoError(t, err)
		if got != (app.FilesConfigItem{Model: "m", Provider: "p"}) {
			t.Fatalf("resolved = %#v", got)
		}
	})

	t.Run("nil service and pre-canceled context", func(t *testing.T) {
		var service *app.KnowledgeBaseSearchService
		_, err := service.ResolveFileEmbeddingModel(context.Background(), "user-1", "")
		assertSearchErrorsIs(t, err, app.ErrSearchServiceRequired)

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		env := newSearchEnv("user-1", "")
		_, err = env.service("user-1", "").ResolveFileEmbeddingModel(ctx, "user-1", "")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
		if len(env.userSettings.calls) != 0 || env.deployment.calls != 0 {
			t.Fatalf("canceled resolve touched ports: settings=%#v deployment=%d", env.userSettings.calls, env.deployment.calls)
		}
	})
}
