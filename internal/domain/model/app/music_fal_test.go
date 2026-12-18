package app_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

func TestBuildFalMusicInputBuiltins(t *testing.T) {
	t.Run("MiniMax Music 2.6 maps lyrics, style and audio settings", func(t *testing.T) {
		got := app.BuildFalMusicInput("fal-ai/minimax-music/v2.6", app.MusicGenerationParams{
			Bitrate:    128000,
			Format:     "mp3",
			Lyrics:     "[verse]\nhello",
			Prompt:     "City pop night drive",
			SampleRate: 44100,
			Style:      "female vocal",
		})
		want := map[string]any{
			"audio_setting": map[string]any{
				"bitrate":     128000,
				"format":      "mp3",
				"sample_rate": 44100,
			},
			"lyrics": "[verse]\nhello",
			"prompt": "City pop night drive, female vocal",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})

	t.Run("MiniMax Music 2.6 lyrics optimizer and instrumental rules", func(t *testing.T) {
		if got, want := app.BuildFalMusicInput("fal-ai/minimax-music/v2.6", app.MusicGenerationParams{
			Prompt: "lo-fi beat",
		}), map[string]any{
			"lyrics_optimizer": true,
			"prompt":           "lo-fi beat",
		}; !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}

		if got, want := app.BuildFalMusicInput("fal-ai/minimax-music/v2.6", app.MusicGenerationParams{
			Instrumental:    true,
			Lyrics:          "ignored",
			LyricsOptimizer: true,
			Prompt:          "lo-fi beat",
		}), map[string]any{
			"is_instrumental": true,
			"prompt":          "lo-fi beat",
		}; !reflect.DeepEqual(got, want) {
			t.Fatalf("instrumental got %#v, want %#v", got, want)
		}

		if got, want := app.BuildFalMusicInput("fal-ai/minimax-music/v2.6", app.MusicGenerationParams{
			Lyrics:          "la la",
			LyricsOptimizer: true,
			Prompt:          "pop",
		}), map[string]any{
			"lyrics":           "la la",
			"lyrics_optimizer": true,
			"prompt":           "pop",
		}; !reflect.DeepEqual(got, want) {
			t.Fatalf("lyrics+optimizer got %#v, want %#v", got, want)
		}

		// Empty/whitespace lyrics count as absent; duration is not a v2.6 field.
		if got, want := app.BuildFalMusicInput("fal-ai/minimax-music/v2.6", app.MusicGenerationParams{
			Duration: 30,
			Lyrics:   "   ",
			Prompt:   "",
		}), map[string]any{
			"lyrics_optimizer": true,
			"prompt":           "",
		}; !reflect.DeepEqual(got, want) {
			t.Fatalf("whitespace lyrics got %#v, want %#v", got, want)
		}
	})

	t.Run("ACE-Step maps style into caption and instrumental into lyrics tag", func(t *testing.T) {
		got := app.BuildFalMusicInput("fal-ai/ace-step-1.5", app.MusicGenerationParams{
			Duration:     45,
			Instrumental: true,
			Lyrics:       "ignored",
			Prompt:       "calm piano",
			Style:        "ambient, 70 bpm",
		})
		want := map[string]any{
			"duration":    45.0,
			"lyrics":      "[Instrumental]",
			"num_outputs": 1,
			"prompt":      "calm piano, ambient, 70 bpm",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}

		got = app.BuildFalMusicInput("fal-ai/ace-step-1.5", app.MusicGenerationParams{
			Lyrics: "[verse]\nhi",
			Prompt: "pop",
		})
		want = map[string]any{
			"lyrics":      "[verse]\nhi",
			"num_outputs": 1,
			"prompt":      "pop",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("vocal got %#v, want %#v", got, want)
		}
	})

	t.Run("legacy MiniMax uses lyrics as prompt and sends reference audio", func(t *testing.T) {
		got := app.BuildFalMusicInput("fal-ai/minimax-music", app.MusicGenerationParams{
			Lyrics:            "## hello world ##",
			Prompt:            "unused description",
			ReferenceAudioURL: "https://cdn/ref.mp3",
		})
		want := map[string]any{
			"prompt":              "## hello world ##",
			"reference_audio_url": "https://cdn/ref.mp3",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}

		got = app.BuildFalMusicInput("fal-ai/minimax-music", app.MusicGenerationParams{
			Lyrics: "  ",
			Prompt: "fallback description",
		})
		want = map[string]any{"prompt": "fallback description"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("fallback prompt got %#v, want %#v", got, want)
		}
	})

	t.Run("MiniMax Music 3 maps lyrics, duration and caption", func(t *testing.T) {
		got := app.BuildFalMusicInput("minimax/music-3", app.MusicGenerationParams{
			Duration: 30,
			Lyrics:   "la la",
			Prompt:   "pop",
			Style:    "bright",
		})
		want := map[string]any{
			"duration": 30.0,
			"lyrics":   "la la",
			"prompt":   "pop, bright",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}

		got = app.BuildFalMusicInput("minimax/music-3", app.MusicGenerationParams{Prompt: "pop"})
		want = map[string]any{
			"lyrics": "",
			"prompt": "pop",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("empty lyrics got %#v, want %#v", got, want)
		}
	})

	t.Run("generic endpoint maps the shared subset only", func(t *testing.T) {
		got := app.BuildFalMusicInput("acme/audio-model/v2", app.MusicGenerationParams{
			Bitrate:           128000,
			Duration:          12,
			Format:            "wav",
			Instrumental:      false,
			Lyrics:            "hello",
			LyricsOptimizer:   true,
			NegativeStyle:     "metal",
			OutputFormat:      "hex",
			Prompt:            "warm song",
			ReferenceAudioURL: "https://cdn/ref.wav",
			SampleRate:        48000,
			Style:             "jazz",
			Title:             "Morning",
			VocalGender:       "f",
			Watermark:         true,
		})
		want := map[string]any{
			"prompt":              "warm song, jazz",
			"lyrics":              "hello",
			"duration":            12.0,
			"reference_audio_url": "https://cdn/ref.wav",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}

		got = app.BuildFalMusicInput("acme/audio-model/v2", app.MusicGenerationParams{
			Instrumental: true,
			Lyrics:       "ignored vocals",
			Prompt:       "beat",
		})
		want = map[string]any{
			"instrumental": true,
			"prompt":       "beat",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("instrumental generic got %#v, want %#v", got, want)
		}
	})

	t.Run("builtin model check", func(t *testing.T) {
		for _, model := range []string{
			"fal-ai/ace-step-1.5",
			"fal-ai/minimax-music",
			"fal-ai/minimax-music/v2.6",
			"minimax/music-3",
		} {
			if !app.IsBuiltinFalMusicModel(model) {
				t.Fatalf("%s should be builtin", model)
			}
		}
		if app.IsBuiltinFalMusicModel("acme/music") {
			t.Fatal("acme/music must not be builtin")
		}
	})

	t.Run("params JSON ignores unknown fields", func(t *testing.T) {
		var params app.MusicGenerationParams
		err := json.Unmarshal([]byte(`{
			"prompt":"hello","style":"pop","duration":31,
			"lyrics":"la","referenceAudioUrl":"https://cdn/ref.mp3",
			"negativeStyle":"noise","format":"mp3","sampleRate":44100,
			"bitrate":128000,"lyricsOptimizer":true,"unknownField":"ignored"
		}`), &params)
		if err != nil {
			t.Fatalf("unmarshal params: %v", err)
		}
		if params.Prompt != "hello" || params.Style != "pop" || params.Duration != 31 ||
			params.Lyrics != "la" || params.ReferenceAudioURL != "https://cdn/ref.mp3" ||
			params.NegativeStyle != "noise" || params.Format != "mp3" ||
			params.SampleRate != 44100 || params.Bitrate != 128000 || !params.LyricsOptimizer {
			t.Fatalf("unexpected params: %+v", params)
		}
	})
}

func TestFalSchemaExtractionAndCoerce(t *testing.T) {
	openapi := map[string]any{
		"components": map[string]any{
			"schemas": map[string]any{
				"Duration": map[string]any{
					"anyOf": []any{
						map[string]any{"type": "string", "enum": []any{"4", "8s", "30"}},
					},
					"default": "8s",
				},
				"Input": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"prompt":   map[string]any{"type": "string"},
						"duration": map[string]any{"$ref": "#/components/schemas/Duration"},
						"steps":    map[string]any{"type": "integer"},
						"flag":     map[string]any{"type": "boolean"},
					},
					"required": []any{"prompt"},
				},
			},
		},
		"paths": map[string]any{
			"/acme/music": map[string]any{
				"post": map[string]any{
					"requestBody": map[string]any{
						"content": map[string]any{
							"application/json": map[string]any{
								"schema": map[string]any{"$ref": "#/components/schemas/Input"},
							},
						},
					},
				},
			},
		},
	}

	schema := app.ExtractFalInputSchema(openapi, "acme/music")
	if schema == nil {
		t.Fatal("expected extracted schema")
	}
	if schema.Properties["duration"].Default != "8s" {
		t.Fatalf("ref siblings not preserved: %+v", schema.Properties["duration"])
	}
	if len(schema.Properties["duration"].AnyOf) != 1 ||
		len(schema.Properties["duration"].AnyOf[0].Enum) != 3 {
		t.Fatalf("anyOf not inlined: %+v", schema.Properties["duration"])
	}
	if len(schema.Required) != 1 || schema.Required[0] != "prompt" {
		t.Fatalf("required not preserved: %+v", schema.Required)
	}

	input := map[string]any{
		"prompt":              "hello",
		"duration":            8,
		"steps":               4,
		"flag":                true,
		"reference_audio_url": "https://cdn/ref.wav",
	}
	got := app.CoerceFalInput(input, schema)
	want := map[string]any{
		"prompt":   "hello",
		"duration": "8s",
		"steps":    4,
		"flag":     true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("coerced = %#v, want %#v", got, want)
	}

	// Numeric value not matching an enum becomes its string form; number
	// fields stay numbers; nil schema returns input unchanged.
	got = app.CoerceFalInput(map[string]any{"duration": 99, "steps": 7}, schema)
	want = map[string]any{"duration": "99", "steps": 7}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("coerced fallback = %#v, want %#v", got, want)
	}
	unchanged := map[string]any{"anything": 1}
	if got := app.CoerceFalInput(unchanged, nil); !reflect.DeepEqual(got, unchanged) {
		t.Fatalf("nil schema changed input: %#v", got)
	}
	if got := app.ExtractFalInputSchema(nil, "acme/music"); got != nil {
		t.Fatalf("expected nil for nil openapi, got %+v", got)
	}
}

func TestParseFalMusicOutput(t *testing.T) {
	t.Run("ACE-Step audios list maps every sample with duration", func(t *testing.T) {
		got := app.ParseFalMusicOutput(map[string]any{
			"audio": map[string]any{"content_type": "audio/flac", "url": "https://fal.media/a.flac"},
			"audios": []any{
				map[string]any{
					"audio": map[string]any{"content_type": "audio/flac", "url": "https://fal.media/a.flac"},
					"seed":  1,
				},
				map[string]any{
					"audio": map[string]any{"content_type": "audio/wav", "url": "https://fal.media/b.wav"},
					"seed":  2,
				},
			},
			"duration": 30,
		})
		want := []app.MusicTrack{
			{AudioURL: "https://fal.media/a.flac", ContentType: "audio/flac", Duration: 30},
			{AudioURL: "https://fal.media/b.wav", ContentType: "audio/wav", Duration: 30},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})

	t.Run("single audio ignores non-audio content type", func(t *testing.T) {
		got := app.ParseFalMusicOutput(map[string]any{
			"audio": map[string]any{"content_type": "image/png", "url": "https://fal.media/o.wav"},
		})
		want := []app.MusicTrack{{AudioURL: "https://fal.media/o.wav"}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})

	t.Run("missing audio returns empty list", func(t *testing.T) {
		for _, payload := range []any{
			map[string]any{"seed": 1},
			map[string]any{"audio": map[string]any{}},
			map[string]any{"audios": []any{map[string]any{"seed": 1}}},
			nil,
			"not-an-object",
		} {
			if got := app.ParseFalMusicOutput(payload); len(got) != 0 {
				t.Fatalf("payload %#v produced tracks %#v", payload, got)
			}
		}
	})
}

func TestFalErrorMessageAndTypeMapping(t *testing.T) {
	if got := app.GetFalMusicErrorMessage("plain failure", "fallback"); got != "plain failure" {
		t.Fatalf("string body = %q", got)
	}
	if got := app.GetFalMusicErrorMessage(map[string]any{"detail": "detail failure"}, "fallback"); got != "detail failure" {
		t.Fatalf("detail string = %q", got)
	}
	if got := app.GetFalMusicErrorMessage(map[string]any{
		"detail": []any{
			map[string]any{"msg": "first"},
			map[string]any{"msg": "second"},
			map[string]any{"type": "missing_msg"},
		},
	}, "fallback"); got != "first; second" {
		t.Fatalf("detail array = %q", got)
	}
	if got := app.GetFalMusicErrorMessage(map[string]any{"error": "error string"}, "fallback"); got != "error string" {
		t.Fatalf("error string = %q", got)
	}
	if got := app.GetFalMusicErrorMessage(map[string]any{"detail": ""}, "fallback"); got != "" {
		t.Fatalf("empty detail string should be returned as-is, got %q", got)
	}
	if got := app.GetFalMusicErrorMessage(map[string]any{"detail": []any{}}, "fallback"); got != "fallback" {
		t.Fatalf("fallback = %q", got)
	}
	if got := app.GetFalMusicErrorMessage(nil, "fal returned HTTP 500"); got != "fal returned HTTP 500" {
		t.Fatalf("nil fallback = %q", got)
	}

	cases := []struct {
		status int
		body   any
		want   providers.ErrorType
	}{
		{401, map[string]any{"detail": "invalid key credentials"}, providers.ErrorInvalidAPIKey},
		{403, map[string]any{"detail": "User is locked. Reason: Exhausted balance."}, providers.ErrorInsufficientQuota},
		{403, map[string]any{"detail": "Payment required"}, providers.ErrorInsufficientQuota},
		{403, map[string]any{}, providers.ErrorInsufficientQuota},
		{403, map[string]any{"detail": "Not allowed to access this app"}, providers.ErrorPermissionDenied},
		{404, map[string]any{}, providers.ErrorModelNotFound},
		{422, map[string]any{"detail": []any{map[string]any{"msg": "flagged", "type": "content_policy_violation"}}}, app.ErrorTypeContentModeration},
		{422, map[string]any{"detail": []any{map[string]any{"msg": "field required", "type": "missing"}}}, providers.ErrorProviderBiz},
		{422, map[string]any{"detail": "validation error"}, providers.ErrorProviderBiz},
		{429, map[string]any{}, providers.ErrorRateLimitExceeded},
		{500, map[string]any{}, app.ErrorTypeProviderServiceUnavailable},
		{503, map[string]any{}, app.ErrorTypeProviderServiceUnavailable},
		{400, map[string]any{}, providers.ErrorProviderBiz},
	}
	for _, tc := range cases {
		if got := app.ToFalMusicErrorType(tc.status, tc.body); got != tc.want {
			t.Fatalf("status %d body %#v => %q, want %q", tc.status, tc.body, got, tc.want)
		}
	}
}

func TestMusicInferenceIDHelpers(t *testing.T) {
	if got := app.ToFalMusicInferenceID("fal-ai/minimax-music/v2.6", "req-1"); got != "fal-ai/minimax-music/v2.6/requests/req-1" {
		t.Fatalf("inference id = %q", got)
	}
	endpoint, requestID, err := app.ParseFalMusicInferenceID("fal-ai/minimax-music/v2.6/requests/req-1")
	if err != nil || endpoint != "fal-ai/minimax-music/v2.6" || requestID != "req-1" {
		t.Fatalf("parse = %q %q %v", endpoint, requestID, err)
	}
	if _, _, err := app.ParseFalMusicInferenceID("no-separator"); err == nil {
		t.Fatal("expected error for missing separator")
	}
	if _, _, err := app.ParseFalMusicInferenceID("fal-ai/x/requests/"); err == nil {
		t.Fatal("expected error for empty request id")
	}
	if got := app.ToFalAppID("fal-ai/minimax-music/v2.6"); got != "fal-ai/minimax-music" {
		t.Fatalf("app id = %q", got)
	}
	if got := app.ToFalAppID("minimax/music-3"); got != "minimax/music-3" {
		t.Fatalf("app id = %q", got)
	}
}

func TestMusicPollingDefaults(t *testing.T) {
	if app.DefaultMusicPollInterval != 5*time.Second {
		t.Fatalf("interval = %v", app.DefaultMusicPollInterval)
	}
	if app.DefaultMusicPollTimeout != 10*time.Minute {
		t.Fatalf("timeout = %v", app.DefaultMusicPollTimeout)
	}
	if app.DefaultMusicPollMaxAttempts != 120 {
		t.Fatalf("max attempts = %d", app.DefaultMusicPollMaxAttempts)
	}
	if app.FalQueueBaseURL != "https://queue.fal.run" {
		t.Fatalf("queue base = %q", app.FalQueueBaseURL)
	}
}
