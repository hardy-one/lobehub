package router_test

import (
	"context"
	"errors"
	"reflect"
	"regexp"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model/app/router"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

func TestResolveRoutersDynamicAndEmpty(t *testing.T) {
	t.Run("dynamic resolver receives request context", func(t *testing.T) {
		invoker := &scriptedInvoker{
			fn: func(_ int, _ appInvokeInput, emit protocol.EmitFunc) error {
				return emitText(emit, "ok")
			},
		}
		var got router.ResolveRoutersRequest
		runtime := mustRuntime(t, router.Options{
			ID:          "runtime-1",
			BaseURL:     "https://gateway.example/v1",
			UserID:      "runtime-user",
			WorkspaceID: "runtime-workspace",
			Invoker:     invoker,
			ResolveRouters: func(
				_ context.Context,
				req router.ResolveRoutersRequest,
			) ([]router.Router, error) {
				got = req
				return []router.Router{{
					ID:       "router-a",
					Provider: "openai",
					Models:   []string{"model-a"},
					Options: []router.Option{{
						ID:       "channel-a",
						Provider: "openai",
					}},
				}}, nil
			},
		})
		request := textRequest("model-a")
		request.Metadata = map[string]any{"topicId": "tpc_1", "traceId": "trace-1"}
		request.PricingContext = &router.PricingContext{Plan: "pro", Scope: "personal"}
		request.UserID = "request-user"
		request.Request.Tools = []protocol.Tool{{
			Type:     "function",
			Function: protocol.FunctionDefinition{Name: "lookup"},
		}}

		result, err := runtime.Chat(context.Background(), request, nil)
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if result.Serving == nil || result.Serving.ChannelID != "channel-a" {
			t.Fatalf("serving = %#v", result.Serving)
		}
		if got.Model != "model-a" || got.BaseURL != "https://gateway.example/v1" ||
			got.UserID != "request-user" || got.WorkspaceID != "runtime-workspace" {
			t.Fatalf("resolve request = %#v", got)
		}
		if got.Metadata["topicId"] != "tpc_1" || got.Metadata["traceId"] != "trace-1" {
			t.Fatalf("resolve metadata = %#v", got.Metadata)
		}
		if got.PricingContext == nil || got.PricingContext.Plan != "pro" {
			t.Fatalf("pricing context = %#v", got.PricingContext)
		}
		if got.ToolsCount != 1 {
			t.Fatalf("tools count = %d, want 1", got.ToolsCount)
		}
	})

	t.Run("empty dynamic resolver is NoAvailableProvider", func(t *testing.T) {
		runtime := mustRuntime(t, router.Options{
			Invoker: &scriptedInvoker{fn: func(int, appInvokeInput, protocol.EmitFunc) error {
				t.Fatal("invoker must not run")
				return nil
			}},
			ResolveRouters: func(context.Context, router.ResolveRoutersRequest) ([]router.Router, error) {
				return nil, nil
			},
		})
		result, err := runtime.Chat(context.Background(), textRequest("model-a"), nil)
		if !router.IsKind(err, router.ErrorKindNoAvailableProvider) {
			t.Fatalf("error = %v, want no_available_provider", err)
		}
		if result == nil || result.RequestID == "" || len(result.Attempts) != 0 {
			t.Fatalf("result = %#v", result)
		}
		if err.Error() == "" || !stringsContains(err.Error(), "empty providers") {
			t.Fatalf("error text = %q", err.Error())
		}
	})

	t.Run("empty static routers is NoAvailableProvider", func(t *testing.T) {
		runtime := mustRuntime(t, router.Options{
			Routers: nil,
			Invoker: &scriptedInvoker{fn: func(int, appInvokeInput, protocol.EmitFunc) error {
				t.Fatal("invoker must not run")
				return nil
			}},
		})
		_, err := runtime.Chat(context.Background(), textRequest("model-a"), nil)
		if !router.IsKind(err, router.ErrorKindNoAvailableProvider) {
			t.Fatalf("error = %v, want no_available_provider", err)
		}
	})

	t.Run("dynamic resolver error is typed", func(t *testing.T) {
		sentinel := errors.New("catalog unavailable")
		runtime := mustRuntime(t, router.Options{
			Invoker: &scriptedInvoker{fn: func(int, appInvokeInput, protocol.EmitFunc) error {
				t.Fatal("invoker must not run")
				return nil
			}},
			ResolveRouters: func(context.Context, router.ResolveRoutersRequest) ([]router.Router, error) {
				return nil, sentinel
			},
		})
		_, err := runtime.Chat(context.Background(), textRequest("model-a"), nil)
		if !router.IsKind(err, router.ErrorKindRouteResolution) || !errors.Is(err, sentinel) {
			t.Fatalf("error = %v, want route_resolution wrapping sentinel", err)
		}
	})
}

func TestRoutePriority(t *testing.T) {
	invoker := &scriptedInvoker{
		fn: func(_ int, _ appInvokeInput, emit protocol.EmitFunc) error {
			return emitText(emit, "ok")
		},
	}
	routers := []router.Router{
		{
			ID:             "anthropic-route",
			Provider:       "claude",
			APIType:        "anthropic",
			BaseURLPattern: regexp.MustCompile(`/anthropic/?$`),
			Models:         []string{"claude-3"},
			Options:        []router.Option{{ID: "anthropic-channel"}},
		},
		{
			ID:       "openai-route",
			Provider: "openai",
			APIType:  "openai",
			Models:   []string{"gpt-4", "test-model"},
			Options:  []router.Option{{ID: "openai-channel"}},
		},
		{
			ID:       "last-route",
			Provider: "openai",
			APIType:  "openai",
			Models:   []string{"other-model"},
			Options:  []router.Option{{ID: "last-channel"}},
		},
	}

	t.Run("baseURLPattern beats models", func(t *testing.T) {
		runtime := mustRuntime(t, router.Options{
			Routers: routers,
			BaseURL: "https://api.example.com/anthropic",
			Invoker: invoker,
		})
		result, err := runtime.Chat(context.Background(), textRequest("test-model"), nil)
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if result.Serving.ChannelID != "anthropic-channel" {
			t.Fatalf("serving channel = %q, want anthropic-channel", result.Serving.ChannelID)
		}
	})

	t.Run("models match when baseURL does not match", func(t *testing.T) {
		runtime := mustRuntime(t, router.Options{
			Routers: routers,
			BaseURL: "https://api.example.com/openai",
			Invoker: invoker,
		})
		result, err := runtime.Chat(context.Background(), textRequest("gpt-4"), nil)
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if result.Serving.ChannelID != "openai-channel" {
			t.Fatalf("serving channel = %q, want openai-channel", result.Serving.ChannelID)
		}
	})

	t.Run("unknown model falls back to last router", func(t *testing.T) {
		runtime := mustRuntime(t, router.Options{
			Routers: routers,
			Invoker: invoker,
		})
		result, err := runtime.Chat(context.Background(), textRequest("unknown-model"), nil)
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if result.Serving.ChannelID != "last-channel" {
			t.Fatalf("serving channel = %q, want last-channel", result.Serving.ChannelID)
		}
	})

	t.Run("empty models last router is catch-all", func(t *testing.T) {
		catchAll := []router.Router{
			{
				ID:       "specific",
				Provider: "openai",
				Models:   []string{"gpt-4"},
				Options:  []router.Option{{ID: "specific-channel"}},
			},
			{
				ID:       "catch-all",
				Provider: "openai",
				Models:   []string{},
				Options:  []router.Option{{ID: "catch-all-channel"}},
			},
		}
		runtime := mustRuntime(t, router.Options{Routers: catchAll, Invoker: invoker})
		result, err := runtime.Chat(context.Background(), textRequest("any-model"), nil)
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if result.Serving.ChannelID != "catch-all-channel" {
			t.Fatalf("serving channel = %q", result.Serving.ChannelID)
		}
	})

	t.Run("disabled routers are skipped", func(t *testing.T) {
		disabled := []router.Router{
			{
				ID:      "disabled",
				Enabled: boolPtr(false),
				Models:  []string{"gpt-4"},
				Options: []router.Option{{ID: "disabled-channel"}},
			},
			{
				ID:       "active",
				Provider: "openai",
				Models:   []string{"gpt-4"},
				Options:  []router.Option{{ID: "active-channel"}},
			},
		}
		runtime := mustRuntime(t, router.Options{Routers: disabled, Invoker: invoker})
		result, err := runtime.Chat(context.Background(), textRequest("gpt-4"), nil)
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if result.Serving.ChannelID != "active-channel" {
			t.Fatalf("serving channel = %q", result.Serving.ChannelID)
		}
	})

	t.Run("all routers disabled is NoAvailableProvider", func(t *testing.T) {
		disabled := []router.Router{{
			ID:      "disabled",
			Enabled: boolPtr(false),
			Models:  []string{"gpt-4"},
			Options: []router.Option{{ID: "disabled-channel"}},
		}}
		runtime := mustRuntime(t, router.Options{Routers: disabled, Invoker: invoker})
		if _, err := runtime.Chat(
			context.Background(),
			textRequest("gpt-4"),
			nil,
		); !router.IsKind(err, router.ErrorKindNoAvailableProvider) {
			t.Fatalf("error = %v, want no_available_provider", err)
		}
	})
}

func TestExportedRoutingSelectionAPI(t *testing.T) {
	invoker := &scriptedInvoker{fn: func(int, appInvokeInput, protocol.EmitFunc) error {
		t.Fatal("selection APIs must not invoke the model")
		return nil
	}}
	runtime := mustRuntime(t, router.Options{
		ID:      "runtime-1",
		BaseURL: "https://api.example.com/anthropic",
		Invoker: invoker,
		Routers: []router.Router{
			{
				ID:             "base-url",
				Provider:       "claude",
				APIType:        "anthropic",
				BaseURLPattern: regexp.MustCompile("/anthropic/?$"),
				Options:        []router.Option{{ID: "anthropic-channel"}},
			},
			{
				ID:       "models",
				Provider: "openai",
				Models:   []string{"gpt-4"},
				Options: []router.Option{
					{ID: "openai-1"},
					{ID: "openai-2"},
				},
			},
		},
	})

	routers, err := runtime.ResolveRouters(context.Background(), textRequest("gpt-4"))
	if err != nil || len(routers) != 2 {
		t.Fatalf("resolve routers = %#v, err=%v", routers, err)
	}
	matched, err := runtime.ResolveMatchedRouter(context.Background(), textRequest("gpt-4"))
	if err != nil || matched.ID != "base-url" {
		t.Fatalf("matched router = %#v, err=%v", matched, err)
	}
	selection, err := runtime.SelectRoute(context.Background(), textRequest("any-model"))
	if err != nil {
		t.Fatalf("select route: %v", err)
	}
	if selection.Router.ID != "base-url" || len(selection.Options) != 1 ||
		selection.FirstChannelID != "anthropic-channel" || selection.Pinned {
		t.Fatalf("selection = %#v", selection)
	}
	// Mutating the returned option copy must not alter router configuration.
	selection.Options[0].ID = "mutated"
	again, err := runtime.SelectRoute(context.Background(), textRequest("any-model"))
	if err != nil {
		t.Fatalf("select route again: %v", err)
	}
	if again.Options[0].ID != "anthropic-channel" {
		t.Fatalf("selection options were shared: %#v", again.Options)
	}
	if _, err := runtime.SelectRoute(context.Background(), router.ChatRequest{}); !router.IsKind(
		err,
		router.ErrorKindInvalidRequest,
	) {
		t.Fatalf("missing model error = %v", err)
	}
}

func TestDynamicModelsResolver(t *testing.T) {
	invoker := &scriptedInvoker{
		fn: func(_ int, _ appInvokeInput, emit protocol.EmitFunc) error {
			return emitText(emit, "ok")
		},
	}
	var seen router.ModelResolveContext
	runtime := mustRuntime(t, router.Options{
		Invoker: invoker,
		Routers: []router.Router{
			{
				ID:       "dynamic",
				Provider: "openai",
				ModelsFunc: func(_ context.Context, req router.ModelResolveContext) ([]string, error) {
					seen = req
					if req.Metadata["tier"] == "pro" {
						return []string{"dyn-model"}, nil
					}
					return nil, nil
				},
				Options: []router.Option{{ID: "dynamic-channel"}},
			},
			{
				ID:       "fallback",
				Provider: "openai",
				Models:   []string{"static-model"},
				Options:  []router.Option{{ID: "fallback-channel"}},
			},
		},
	})

	request := textRequest("dyn-model")
	request.Metadata = map[string]any{"tier": "pro"}
	request.PricingContext = &router.PricingContext{Plan: "pro", Scope: "personal"}
	result, err := runtime.Chat(context.Background(), request, nil)
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if result.Serving.ChannelID != "dynamic-channel" {
		t.Fatalf("serving channel = %q", result.Serving.ChannelID)
	}
	if seen.Model != "dyn-model" || seen.Metadata["tier"] != "pro" ||
		seen.PricingContext == nil || seen.PricingContext.Plan != "pro" {
		t.Fatalf("model resolve context = %#v", seen)
	}

	fallbackResult, err := runtime.Chat(context.Background(), textRequest("dyn-model"), nil)
	if err != nil {
		t.Fatalf("fallback chat: %v", err)
	}
	if fallbackResult.Serving.ChannelID != "fallback-channel" {
		t.Fatalf("serving channel = %q, want fallback-channel", fallbackResult.Serving.ChannelID)
	}
}

func TestDynamicModelsResolverError(t *testing.T) {
	sentinel := errors.New("model catalog down")
	runtime := mustRuntime(t, router.Options{
		Invoker: &scriptedInvoker{fn: func(int, appInvokeInput, protocol.EmitFunc) error {
			t.Fatal("invoker must not run")
			return nil
		}},
		Routers: []router.Router{{
			ID: "dynamic",
			ModelsFunc: func(context.Context, router.ModelResolveContext) ([]string, error) {
				return nil, sentinel
			},
			Options: []router.Option{{ID: "channel"}},
		}},
	})
	_, err := runtime.Chat(context.Background(), textRequest("m"), nil)
	if !router.IsKind(err, router.ErrorKindModelResolution) || !errors.Is(err, sentinel) {
		t.Fatalf("error = %v, want model_resolution wrapping sentinel", err)
	}
}

func TestOptionEligibilityFilters(t *testing.T) {
	t.Run("allowed api types filter options", func(t *testing.T) {
		seen := []string{}
		invoker := &scriptedInvoker{fn: func(_ int, input appInvokeInput, emit protocol.EmitFunc) error {
			seen = append(seen, attemptChannel(input))
			return upstreamHTTP(429, providers.ErrorRateLimitExceeded, "rate limit")
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{{
				ID:       "r",
				Provider: "openai",
				Models:   []string{"m"},
				Options: []router.Option{
					{ID: "anthropic", APIType: "anthropic"},
					{ID: "openai", APIType: "openai"},
					{ID: "google", APIType: "google"},
				},
			}},
		})
		request := textRequest("m")
		request.AllowedAPITypes = []router.APIType{"google"}
		_, err := runtime.Chat(context.Background(), request, nil)
		if !router.IsKind(err, router.ErrorKindAllAttemptsFailed) {
			t.Fatalf("error = %v", err)
		}
		if !reflect.DeepEqual(seen, []string{"google"}) {
			t.Fatalf("attempted = %v, want [google]", seen)
		}
	})

	t.Run("raw audio uses baseline allowlist", func(t *testing.T) {
		seen := []string{}
		invoker := &scriptedInvoker{fn: func(_ int, input appInvokeInput, emit protocol.EmitFunc) error {
			seen = append(seen, attemptChannel(input))
			return upstreamHTTP(429, providers.ErrorRateLimitExceeded, "rate limit")
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{{
				ID:       "r",
				Provider: "openai",
				Models:   []string{"m"},
				Options: []router.Option{
					{ID: "anthropic", APIType: "anthropic"},
					{ID: "openai", APIType: "openai"},
					{ID: "xai", APIType: "xai"},
					{ID: "google", APIType: "google"},
					{ID: "xiaomi", APIType: "xiaomimimo"},
				},
			}},
		})
		request := textRequest("m")
		request.RawAudioInput = true
		_, err := runtime.Chat(context.Background(), request, nil)
		if !router.IsKind(err, router.ErrorKindAllAttemptsFailed) {
			t.Fatalf("error = %v", err)
		}
		if !reflect.DeepEqual(seen, []string{"openai", "google", "xiaomi"}) {
			t.Fatalf("attempted = %v, want [openai google xiaomi]", seen)
		}
	})

	t.Run("raw audio with no compatible route is typed", func(t *testing.T) {
		runtime := mustRuntime(t, router.Options{
			Invoker: &scriptedInvoker{fn: func(int, appInvokeInput, protocol.EmitFunc) error {
				t.Fatal("invoker must not run")
				return nil
			}},
			Routers: []router.Router{{
				ID:       "r",
				Provider: "openai",
				Models:   []string{"audio-model"},
				Options: []router.Option{
					{ID: "a", APIType: "anthropic"},
					{ID: "b", APIType: "xai"},
				},
			}},
		})
		request := textRequest("audio-model")
		request.RawAudioInput = true
		_, err := runtime.Chat(context.Background(), request, nil)
		if !router.IsKind(err, router.ErrorKindNoEligibleOption) {
			t.Fatalf("error = %v, want no_eligible_option", err)
		}
		if !stringsContains(err.Error(), "No provider route supports raw audio input for model audio-model") {
			t.Fatalf("error = %q", err.Error())
		}
	})

	t.Run("unsupported methods filter options", func(t *testing.T) {
		seen := []string{}
		invoker := &scriptedInvoker{fn: func(_ int, input appInvokeInput, emit protocol.EmitFunc) error {
			seen = append(seen, attemptChannel(input))
			return emitText(emit, "ok")
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{{
				ID:       "r",
				Provider: "openai",
				Models:   []string{"m"},
				Options: []router.Option{
					{ID: "skip", UnsupportedMethods: []router.Method{router.MethodChat}},
					{ID: "keep"},
				},
			}},
		})
		result, err := runtime.Chat(context.Background(), textRequest("m"), nil)
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if result.Serving.ChannelID != "keep" || !reflect.DeepEqual(seen, []string{"keep"}) {
			t.Fatalf("serving = %q attempted = %v", result.Serving.ChannelID, seen)
		}
	})

	t.Run("all options unsupported is CapabilityNotSupported", func(t *testing.T) {
		runtime := mustRuntime(t, router.Options{
			Invoker: &scriptedInvoker{fn: func(int, appInvokeInput, protocol.EmitFunc) error {
				t.Fatal("invoker must not run")
				return nil
			}},
			Routers: []router.Router{{
				ID:       "r",
				Provider: "openai",
				Models:   []string{"m"},
				Options: []router.Option{
					{ID: "a", UnsupportedMethods: []router.Method{router.MethodChat}},
				},
			}},
		})
		_, err := runtime.Chat(context.Background(), textRequest("m"), nil)
		if !router.IsKind(err, router.ErrorKindCapabilityNotSupported) {
			t.Fatalf("error = %v, want capability_not_supported", err)
		}
	})

	t.Run("declared protocols filter options", func(t *testing.T) {
		seen := []string{}
		invoker := &scriptedInvoker{fn: func(_ int, input appInvokeInput, emit protocol.EmitFunc) error {
			seen = append(seen, attemptChannel(input))
			return emitText(emit, "ok")
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{{
				ID:        "r",
				Provider:  "openai",
				Protocols: []providers.Protocol{providers.ProtocolAnthropic},
				Models:    []string{"m"},
				Options: []router.Option{
					{ID: "anthropic-inherited"},
					{ID: "openai-override", Protocol: providers.ProtocolOpenAIChat},
				},
			}},
		})
		request := textRequest("m")
		request.AllowedProtocols = []providers.Protocol{providers.ProtocolOpenAIChat}
		result, err := runtime.Chat(context.Background(), request, nil)
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if result.Serving.ChannelID != "openai-override" ||
			!reflect.DeepEqual(seen, []string{"openai-override"}) {
			t.Fatalf("serving = %q attempted = %v", result.Serving.ChannelID, seen)
		}
	})

	t.Run("declared supported api types filter options", func(t *testing.T) {
		runtime := mustRuntime(t, router.Options{
			Invoker: &scriptedInvoker{fn: func(int, appInvokeInput, protocol.EmitFunc) error {
				t.Fatal("invoker must not run")
				return nil
			}},
			Routers: []router.Router{{
				ID:                "r",
				Provider:          "openai",
				SupportedAPITypes: []router.APIType{"openai"},
				Models:            []string{"m"},
				Options:           []router.Option{{ID: "a", APIType: "anthropic"}},
			}},
		})
		_, err := runtime.Chat(context.Background(), textRequest("m"), nil)
		if !router.IsKind(err, router.ErrorKindNoEligibleOption) {
			t.Fatalf("error = %v, want no_eligible_option", err)
		}
	})

	t.Run("capabilities filter tools and raw audio", func(t *testing.T) {
		capabilities := &providers.Capabilities{Streaming: true, Tools: false, AudioInput: false}
		runtime := mustRuntime(t, router.Options{
			Invoker: &scriptedInvoker{fn: func(int, appInvokeInput, protocol.EmitFunc) error {
				t.Fatal("invoker must not run")
				return nil
			}},
			Routers: []router.Router{{
				ID:           "r",
				Provider:     "openai",
				Models:       []string{"m"},
				Capabilities: capabilities,
				Options:      []router.Option{{ID: "a"}},
			}},
		})
		withTools := textRequest("m")
		withTools.Request.Tools = []protocol.Tool{{
			Type:     "function",
			Function: protocol.FunctionDefinition{Name: "lookup"},
		}}
		if _, err := runtime.Chat(context.Background(), withTools, nil); !router.IsKind(
			err,
			router.ErrorKindCapabilityNotSupported,
		) {
			t.Fatalf("tools error = %v, want capability_not_supported", err)
		}
		withAudio := textRequest("m")
		withAudio.RawAudioInput = true
		withAudio.AllowedAPITypes = []router.APIType{"openai"}
		if _, err := runtime.Chat(context.Background(), withAudio, nil); !router.IsKind(
			err,
			router.ErrorKindCapabilityNotSupported,
		) {
			t.Fatalf("audio error = %v, want capability_not_supported", err)
		}
	})

	t.Run("empty and disabled options are typed", func(t *testing.T) {
		emptyRuntime := mustRuntime(t, router.Options{
			Invoker: &scriptedInvoker{fn: func(int, appInvokeInput, protocol.EmitFunc) error {
				return nil
			}},
			Routers: []router.Router{{
				ID:       "r",
				Provider: "openai",
				Models:   []string{"m"},
			}},
		})
		if _, err := emptyRuntime.Chat(context.Background(), textRequest("m"), nil); !router.IsKind(
			err,
			router.ErrorKindInvalidConfiguration,
		) {
			t.Fatalf("empty options error = %v", err)
		}
		disabledRuntime := mustRuntime(t, router.Options{
			Invoker: &scriptedInvoker{fn: func(int, appInvokeInput, protocol.EmitFunc) error {
				return nil
			}},
			Routers: []router.Router{{
				ID:       "r",
				Provider: "openai",
				Models:   []string{"m"},
				Options:  []router.Option{{ID: "a", Enabled: boolPtr(false)}},
			}},
		})
		if _, err := disabledRuntime.Chat(
			context.Background(),
			textRequest("m"),
			nil,
		); !router.IsKind(err, router.ErrorKindNoEligibleOption) {
			t.Fatalf("disabled options error = %v", err)
		}
	})
}

func TestSortRouterOptions(t *testing.T) {
	t.Run("reorders options and receives request context", func(t *testing.T) {
		seen := []string{}
		invoker := &scriptedInvoker{fn: func(_ int, input appInvokeInput, emit protocol.EmitFunc) error {
			seen = append(seen, attemptChannel(input))
			return emitText(emit, "ok")
		}}
		var got router.SortRouterOptionsRequest
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			UserID:  "runtime-user",
			Routers: []router.Router{{
				ID:       "router-1",
				Provider: "openai",
				Models:   []string{"m"},
				Options: []router.Option{
					{ID: "first"},
					{ID: "second"},
				},
			}},
			SortRouterOptions: func(
				_ context.Context,
				req router.SortRouterOptionsRequest,
			) ([]router.Option, error) {
				got = req
				reversed := []router.Option{req.Options[1], req.Options[0]}
				return reversed, nil
			},
		})
		request := textRequest("m")
		request.Metadata = map[string]any{"sticky": "channel-b"}
		request.Request.Tools = []protocol.Tool{{Type: "function"}}
		result, err := runtime.Chat(context.Background(), request, nil)
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if result.Serving.ChannelID != "second" || !reflect.DeepEqual(seen, []string{"second"}) {
			t.Fatalf("serving = %q attempted = %v", result.Serving.ChannelID, seen)
		}
		if got.RouterID != "router-1" || got.Method != router.MethodChat ||
			got.Model != "m" || got.UserID != "runtime-user" ||
			got.Metadata["sticky"] != "channel-b" || got.ToolsCount != 1 {
			t.Fatalf("sort request = %#v", got)
		}
	})

	t.Run("invalid result and errors keep original order", func(t *testing.T) {
		cases := []struct {
			name   string
			sorter func(context.Context, router.SortRouterOptionsRequest) ([]router.Option, error)
		}{
			{
				name: "drops an option",
				sorter: func(_ context.Context, req router.SortRouterOptionsRequest) ([]router.Option, error) {
					return req.Options[:1], nil
				},
			},
			{
				name: "duplicates an option",
				sorter: func(_ context.Context, req router.SortRouterOptionsRequest) ([]router.Option, error) {
					return []router.Option{req.Options[0], req.Options[0]}, nil
				},
			},
			{
				name: "mutates an option",
				sorter: func(_ context.Context, req router.SortRouterOptionsRequest) ([]router.Option, error) {
					req.Options[0].ID = "mutated"
					req.Options[0], req.Options[1] = req.Options[1], req.Options[0]
					return req.Options, nil
				},
			},
			{
				name: "returns error",
				sorter: func(context.Context, router.SortRouterOptionsRequest) ([]router.Option, error) {
					return nil, errors.New("sorter unavailable")
				},
			},
			{
				name: "panics",
				sorter: func(context.Context, router.SortRouterOptionsRequest) ([]router.Option, error) {
					panic("sorter boom")
				},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				seen := []string{}
				invoker := &scriptedInvoker{fn: func(_ int, input appInvokeInput, emit protocol.EmitFunc) error {
					seen = append(seen, attemptChannel(input))
					return emitText(emit, "ok")
				}}
				runtime := mustRuntime(t, router.Options{
					Invoker:           invoker,
					SortRouterOptions: tc.sorter,
					Routers: []router.Router{{
						ID:       "router-1",
						Provider: "openai",
						Models:   []string{"m"},
						Options: []router.Option{
							{ID: "first"},
							{ID: "second"},
						},
					}},
				})
				result, err := runtime.Chat(context.Background(), textRequest("m"), nil)
				if err != nil {
					t.Fatalf("chat: %v", err)
				}
				if result.Serving.ChannelID != "first" || !reflect.DeepEqual(seen, []string{"first"}) {
					t.Fatalf("serving = %q attempted = %v", result.Serving.ChannelID, seen)
				}
			})
		}
	})

	t.Run("single option does not invoke sort hook", func(t *testing.T) {
		called := false
		runtime := mustRuntime(t, router.Options{
			Invoker: &scriptedInvoker{fn: func(_ int, _ appInvokeInput, emit protocol.EmitFunc) error {
				return emitText(emit, "ok")
			}},
			SortRouterOptions: func(
				context.Context,
				router.SortRouterOptionsRequest,
			) ([]router.Option, error) {
				called = true
				return nil, nil
			},
			Routers: []router.Router{{
				ID:       "router-1",
				Provider: "openai",
				Models:   []string{"m"},
				Options:  []router.Option{{ID: "only"}},
			}},
		})
		if _, err := runtime.Chat(context.Background(), textRequest("m"), nil); err != nil {
			t.Fatalf("chat: %v", err)
		}
		if called {
			t.Fatal("sort hook was called for a single option")
		}
	})
}

func TestPinnedRoute(t *testing.T) {
	t.Run("pinned router and channel bypass routing and fallback", func(t *testing.T) {
		seen := []string{}
		invoker := &scriptedInvoker{fn: func(_ int, input appInvokeInput, emit protocol.EmitFunc) error {
			seen = append(seen, attemptChannel(input))
			if attemptChannel(input) == "pinned" {
				return upstreamHTTP(429, providers.ErrorRateLimitExceeded, "rate limit")
			}
			return emitText(emit, "fallback")
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			BaseURL: "https://api.example.com/anthropic",
			Routers: []router.Router{
				{
					ID:             "base-url-router",
					Provider:       "claude",
					BaseURLPattern: regexp.MustCompile("anthropic"),
					Options:        []router.Option{{ID: "base-url-channel"}},
				},
				{
					ID:       "other",
					Provider: "openai",
					Options: []router.Option{
						{ID: "pinned"},
						{ID: "second"},
					},
				},
			},
		})
		request := textRequest("m")
		request.PinnedRoute = &router.PinnedRoute{RouterID: "other", ChannelID: "pinned"}
		_, err := runtime.Chat(context.Background(), request, nil)
		if !router.IsKind(err, router.ErrorKindAllAttemptsFailed) {
			t.Fatalf("error = %v, want all_attempts_failed", err)
		}
		if !reflect.DeepEqual(seen, []string{"pinned"}) {
			t.Fatalf("attempted = %v, want [pinned]", seen)
		}
	})

	t.Run("pinned channel id locates router", func(t *testing.T) {
		seen := []string{}
		invoker := &scriptedInvoker{fn: func(_ int, input appInvokeInput, emit protocol.EmitFunc) error {
			seen = append(seen, attemptChannel(input))
			return emitText(emit, "ok")
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{
				{
					ID:       "first",
					Provider: "openai",
					Options:  []router.Option{{ID: "first-channel"}},
				},
				{
					ID:       "second",
					Provider: "openai",
					Options:  []router.Option{{ID: "target-channel"}},
				},
			},
		})
		request := textRequest("m")
		request.PinnedRoute = &router.PinnedRoute{ChannelID: "target-channel"}
		result, err := runtime.Chat(context.Background(), request, nil)
		if err != nil {
			t.Fatalf("chat: %v", err)
		}
		if result.Serving.ChannelID != "target-channel" ||
			!reflect.DeepEqual(seen, []string{"target-channel"}) {
			t.Fatalf("serving = %q attempted = %v", result.Serving.ChannelID, seen)
		}
	})

	t.Run("pinned route bypasses unsupported method filter", func(t *testing.T) {
		invoker := &scriptedInvoker{fn: func(_ int, _ appInvokeInput, emit protocol.EmitFunc) error {
			return emitText(emit, "ok")
		}}
		runtime := mustRuntime(t, router.Options{
			Invoker: invoker,
			Routers: []router.Router{{
				ID:       "r",
				Provider: "openai",
				Options: []router.Option{{
					ID:                 "pinned",
					UnsupportedMethods: []router.Method{router.MethodChat},
				}},
			}},
		})
		request := textRequest("m")
		request.PinnedRoute = &router.PinnedRoute{RouterID: "r", ChannelID: "pinned"}
		if _, err := runtime.Chat(context.Background(), request, nil); err != nil {
			t.Fatalf("chat: %v", err)
		}
	})

	t.Run("missing router or channel is typed route_unavailable", func(t *testing.T) {
		runtime := mustRuntime(t, router.Options{
			Invoker: &scriptedInvoker{fn: func(int, appInvokeInput, protocol.EmitFunc) error {
				t.Fatal("invoker must not run")
				return nil
			}},
			Routers: []router.Router{{
				ID:       "r",
				Provider: "openai",
				Options:  []router.Option{{ID: "c"}},
			}},
		})
		missingRouter := textRequest("m")
		missingRouter.PinnedRoute = &router.PinnedRoute{RouterID: "missing"}
		if _, err := runtime.Chat(
			context.Background(),
			missingRouter,
			nil,
		); !router.IsKind(err, router.ErrorKindRouteUnavailable) {
			t.Fatalf("missing router error = %v", err)
		}
		missingChannel := textRequest("m")
		missingChannel.PinnedRoute = &router.PinnedRoute{RouterID: "r", ChannelID: "missing"}
		if _, err := runtime.Chat(
			context.Background(),
			missingChannel,
			nil,
		); !router.IsKind(err, router.ErrorKindRouteUnavailable) {
			t.Fatalf("missing channel error = %v", err)
		}
	})
}
