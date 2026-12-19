package app_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hardy-one/lobehub-native/internal/domain/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol/anthropic"
	"github.com/hardy-one/lobehub-native/internal/domain/model/protocol/ollama"
	"github.com/hardy-one/lobehub-native/internal/domain/model/providers"
)

func TestAssembleSixEnginesAndRejectAdapter(t *testing.T) {
	registry := engineRegistry(t)
	assembler := app.Assembler{Registry: registry}

	cases := []struct {
		provider string
		model    string
		protocol providers.Protocol
		wantURL  string
	}{
		{
			provider: "chat",
			model:    "m-chat",
			protocol: providers.ProtocolOpenAIChat,
			wantURL:  "https://chat.example.test/v1/chat/completions",
		},
		{
			provider: "responses",
			model:    "m-responses",
			protocol: providers.ProtocolOpenAIResponses,
			wantURL:  "https://responses.example.test/v1/responses",
		},
		{
			provider: "claude",
			model:    "m-claude",
			protocol: providers.ProtocolAnthropic,
			wantURL:  "https://claude.example.test/v1/messages",
		},
		{
			provider: "gem",
			model:    "m-gemini",
			protocol: providers.ProtocolGemini,
			wantURL:  "https://gem.example.test/v1beta/models/m-gemini:streamGenerateContent?alt=sse",
		},
		{
			provider: "aws",
			model:    "m-bedrock",
			protocol: providers.ProtocolBedrock,
			wantURL:  "https://bedrock.example.test/model/m-bedrock/converse-stream",
		},
		{
			provider: "local",
			model:    "m-ollama",
			protocol: providers.ProtocolOllama,
			wantURL:  "http://localhost:11434/api/chat",
		},
	}

	for _, tc := range cases {
		t.Run(tc.provider, func(t *testing.T) {
			input := app.InvokeInput{
				Provider:    tc.provider,
				Model:       tc.model,
				Credentials: model.Credential{APIKey: testAPIKey},
				Request: protocol.Request{
					Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
					Stream:   true,
				},
			}

			resolution, err := assembler.Resolve(input)
			if err != nil {
				t.Fatalf("resolve: %v", err)
			}
			if resolution.Protocol != tc.protocol {
				t.Fatalf("protocol = %q, want %q", resolution.Protocol, tc.protocol)
			}

			assembly, err := resolution.Build(input, input.Credentials)
			if err != nil {
				t.Fatalf("build: %v", err)
			}
			if assembly.Adapter == nil {
				t.Fatal("expected a protocol adapter")
			}

			request, err := assembly.Adapter.BuildRequest(context.Background(), assembly.Request)
			if err != nil {
				t.Fatalf("build adapter request: %v", err)
			}
			if request.Method != http.MethodPost {
				t.Fatalf("method = %q, want POST", request.Method)
			}
			if got := request.URL.String(); got != tc.wantURL {
				t.Fatalf("request URL = %q, want %q", got, tc.wantURL)
			}
		})
	}

	_, err := assembler.Resolve(app.InvokeInput{Provider: "dedicated", Model: "m"})
	requireErrorKind(t, err, app.ErrorKindUnsupportedProtocol)

	_, err = assembler.Resolve(app.InvokeInput{Provider: "missing", Model: "m"})
	requireErrorKind(t, err, app.ErrorKindUnknownProvider)

	_, err = assembler.Resolve(app.InvokeInput{
		Provider: "chat",
		Model:    "m",
		Protocol: "grpc",
	})
	requireErrorKind(t, err, app.ErrorKindUnsupportedProtocol)

	_, err = assembler.Resolve(app.InvokeInput{
		Provider: "chat",
		Model:    "m",
		Protocol: providers.ProtocolAdapter,
	})
	requireErrorKind(t, err, app.ErrorKindUnsupportedProtocol)

	_, err = assembler.Resolve(app.InvokeInput{Provider: "chat", Model: "m", APIMode: "streaming"})
	requireErrorKind(t, err, app.ErrorKindInvalidInput)

	_, err = assembler.Resolve(app.InvokeInput{Model: "m"})
	requireErrorKind(t, err, app.ErrorKindInvalidInput)

	_, err = assembler.Resolve(app.InvokeInput{Provider: "chat"})
	requireErrorKind(t, err, app.ErrorKindInvalidInput)
}

func TestProtocolSelectionPrecedenceAndSupportedProtocols(t *testing.T) {
	registry := newRegistry(t, map[string]string{
		"multi": manifestTOML(
			"multi",
			"openai_chat",
			strings.Join([]string{
				`supported_protocols = ["openai_chat", "openai_responses", "anthropic"]`,
				`default_base_url = "https://multi.example.test/v1"`,
				`auth_scheme = "bearer"`,
				`[model_overrides]`,
				`"resp-model" = { api_mode = "responses" }`,
			}, "\n"),
		),
		"onlychat": manifestTOML(
			"onlychat",
			"openai_chat",
			`auth_scheme = "bearer"`,
		),
		"responly": manifestTOML(
			"responly",
			"openai_responses",
			`auth_scheme = "bearer"`,
		),
	})
	assembler := app.Assembler{Registry: registry}

	cases := []struct {
		name    string
		input   app.InvokeInput
		want    providers.Protocol
		wantErr app.ErrorKind
	}{
		{
			name:  "manifest primary",
			input: app.InvokeInput{Provider: "multi", Model: "m"},
			want:  providers.ProtocolOpenAIChat,
		},
		{
			name:  "input api mode responses",
			input: app.InvokeInput{Provider: "multi", Model: "m", APIMode: "responses"},
			want:  providers.ProtocolOpenAIResponses,
		},
		{
			name:  "input api mode chat completions",
			input: app.InvokeInput{Provider: "multi", Model: "m", APIMode: "chat_completions"},
			want:  providers.ProtocolOpenAIChat,
		},
		{
			name:  "model override api mode responses",
			input: app.InvokeInput{Provider: "multi", Model: "resp-model"},
			want:  providers.ProtocolOpenAIResponses,
		},
		{
			name: "model override api mode beats input api mode",
			input: app.InvokeInput{
				Provider: "multi",
				Model:    "resp-model",
				APIMode:  "chat_completions",
			},
			want: providers.ProtocolOpenAIResponses,
		},
		{
			name: "explicit protocol beats model override api mode",
			input: app.InvokeInput{
				Provider: "multi",
				Model:    "resp-model",
				Protocol: providers.ProtocolOpenAIChat,
			},
			want: providers.ProtocolOpenAIChat,
		},
		{
			name: "explicit secondary protocol listed in supported_protocols",
			input: app.InvokeInput{
				Provider: "multi",
				Model:    "m",
				Protocol: providers.ProtocolAnthropic,
			},
			want: providers.ProtocolAnthropic,
		},
		{
			name: "protocol not supported by provider",
			input: app.InvokeInput{
				Provider: "multi",
				Model:    "m",
				Protocol: providers.ProtocolGemini,
			},
			wantErr: app.ErrorKindUnsupportedProtocol,
		},
		{
			name: "chat-only provider cannot select responses",
			input: app.InvokeInput{
				Provider: "onlychat",
				Model:    "m",
				APIMode:  "responses",
			},
			wantErr: app.ErrorKindUnsupportedProtocol,
		},
		{
			name: "responses-only provider cannot select chat completions",
			input: app.InvokeInput{
				Provider: "responly",
				Model:    "m",
				APIMode:  "chat_completions",
			},
			wantErr: app.ErrorKindUnsupportedProtocol,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resolution, err := assembler.Resolve(tc.input)
			if tc.wantErr != "" {
				requireErrorKind(t, err, tc.wantErr)
				return
			}
			if err != nil {
				t.Fatalf("resolve: %v", err)
			}
			if resolution.Protocol != tc.want {
				t.Fatalf("protocol = %q, want %q", resolution.Protocol, tc.want)
			}
		})
	}
}

func TestModelOverridesAndHeaderPriority(t *testing.T) {
	registry := newRegistry(t, map[string]string{
		"over": manifestTOML(
			"over",
			"openai_chat",
			strings.Join([]string{
				`supported_protocols = ["openai_chat", "openai_responses"]`,
				`default_base_url = "https://default.example.test/v1"`,
				`auth_scheme = "bearer"`,
				`[extra_headers]`,
				`"X-Provider" = "provider"`,
				`"X-Shared" = "provider"`,
				`"Authorization" = "Bearer wrong"`,
				`[model_overrides]`,
				`"override-model" = { base_url = "https://override.example.test/v1", stream = false, drop_params = ["max_tokens", "temperature", "tools", "frequency_penalty"], extra_headers = { "X-Model" = "model", "X-Shared" = "model" } }`,
				`"force-stream" = { stream = true }`,
				`"drop-stream" = { drop_params = ["stream"] }`,
			}, "\n"),
		),
	})
	assembler := app.Assembler{Registry: registry}

	maxTokens := 128
	temperature := 0.3
	input := app.InvokeInput{
		Provider:    "over",
		Model:       "override-model",
		Credentials: model.Credential{APIKey: testAPIKey},
		ExtraHeaders: map[string]string{
			"X-Caller": "caller",
			"X-Shared": "caller",
		},
		Request: protocol.Request{
			Messages:    []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
			Stream:      true,
			MaxTokens:   &maxTokens,
			Temperature: &temperature,
			Tools: []protocol.Tool{
				{
					Type: "function",
					Function: protocol.FunctionDefinition{
						Name: "lookup",
					},
				},
			},
		},
	}

	resolution, err := assembler.Resolve(input)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	assembly, err := resolution.Build(input, input.Credentials)
	if err != nil {
		t.Fatalf("build: %v", err)
	}

	if assembly.BaseURL != "https://override.example.test/v1" {
		t.Fatalf("base URL = %q", assembly.BaseURL)
	}
	if assembly.Request.Model != "override-model" {
		t.Fatalf("request model = %q", assembly.Request.Model)
	}
	if assembly.Request.Stream {
		t.Fatal("model override stream=false was not applied")
	}
	if assembly.Request.MaxTokens != nil {
		t.Fatalf("max_tokens was not dropped: %v", *assembly.Request.MaxTokens)
	}
	if assembly.Request.Temperature != nil {
		t.Fatalf("temperature was not dropped: %v", *assembly.Request.Temperature)
	}
	if len(assembly.Request.Tools) != 0 {
		t.Fatalf("tools were not dropped: %#v", assembly.Request.Tools)
	}

	headers := assembly.ClientConfig.Headers
	assertHeader(t, headers, "X-Provider", "provider")
	assertHeader(t, headers, "X-Model", "model")
	assertHeader(t, headers, "X-Shared", "caller")
	assertHeader(t, headers, "X-Caller", "caller")
	assertHeader(t, headers, "Authorization", "Bearer "+testAPIKey)

	request, err := assembly.Adapter.BuildRequest(context.Background(), assembly.Request)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	if got := request.URL.String(); got != "https://override.example.test/v1/chat/completions" {
		t.Fatalf("request URL = %q", got)
	}
	body := decodeJSONBody(t, request)
	if stream, ok := body["stream"].(bool); !ok || stream {
		t.Fatalf("request body stream = %#v, want false", body["stream"])
	}
	for _, dropped := range []string{"max_tokens", "temperature", "tools"} {
		if _, ok := body[dropped]; ok {
			t.Fatalf("dropped parameter %q is still present: %#v", dropped, body)
		}
	}

	forceInput := app.InvokeInput{
		Provider:    "over",
		Model:       "force-stream",
		Credentials: model.Credential{APIKey: testAPIKey},
		Request: protocol.Request{
			Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
			Stream:   false,
		},
	}
	forceResolution, err := assembler.Resolve(forceInput)
	if err != nil {
		t.Fatalf("resolve force-stream: %v", err)
	}
	forceAssembly, err := forceResolution.Build(forceInput, forceInput.Credentials)
	if err != nil {
		t.Fatalf("build force-stream: %v", err)
	}
	if !forceAssembly.Request.Stream {
		t.Fatal("model override stream=true was not applied")
	}

	dropStreamInput := app.InvokeInput{
		Provider:    "over",
		Model:       "drop-stream",
		Credentials: model.Credential{APIKey: testAPIKey},
		Request: protocol.Request{
			Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
			Stream:   true,
		},
	}
	dropResolution, err := assembler.Resolve(dropStreamInput)
	if err != nil {
		t.Fatalf("resolve drop-stream: %v", err)
	}
	dropAssembly, err := dropResolution.Build(dropStreamInput, dropStreamInput.Credentials)
	if err != nil {
		t.Fatalf("build drop-stream: %v", err)
	}
	if dropAssembly.Request.Stream {
		t.Fatal("drop_params stream did not clear Stream")
	}

	for name, value := range map[string]string{
		"Bad\nName": "ok",
		"X-Test":    "bad\r\nvalue",
	} {
		badInput := app.InvokeInput{
			Provider:     "over",
			Model:        "force-stream",
			Credentials:  model.Credential{APIKey: testAPIKey},
			ExtraHeaders: map[string]string{name: value},
		}
		badResolution, resolveErr := assembler.Resolve(badInput)
		if resolveErr != nil {
			t.Fatalf("resolve: %v", resolveErr)
		}
		_, buildErr := badResolution.Build(badInput, badInput.Credentials)
		requireErrorKind(t, buildErr, app.ErrorKindInvalidInput)
	}
}

func TestAuthSchemeMapping(t *testing.T) {
	registry := newRegistry(t, map[string]string{
		"bearer-auth": manifestTOML(
			"bearer-auth",
			"openai_chat",
			"default_base_url = \"https://bearer.example.test/v1\"\nauth_scheme = \"bearer\"",
		),
		"header-auth": manifestTOML(
			"header-auth",
			"openai_chat",
			strings.Join([]string{
				`default_base_url = "https://header.example.test/v1"`,
				`auth_scheme = "header"`,
				`auth_header = "X-Custom-Key"`,
				`auth_prefix = "Token "`,
			}, "\n"),
		),
		"none-auth": manifestTOML(
			"none-auth",
			"openai_chat",
			"default_base_url = \"https://none.example.test/v1\"\nauth_scheme = \"none\"",
		),
		"secondary-bearer": manifestTOML(
			"secondary-bearer",
			"openai_chat",
			strings.Join([]string{
				`supported_protocols = ["openai_chat", "anthropic"]`,
				`default_base_url = "https://secondary.example.test/v1"`,
				`auth_scheme = "bearer"`,
				`[protocol_base_urls]`,
				`anthropic = "https://secondary.example.test/anthropic"`,
			}, "\n"),
		),
		"sigv4":  manifestTOML("sigv4", "bedrock", `auth_scheme = "aws_sigv4"`),
		"vertex": manifestTOML("vertex", "gemini", `auth_scheme = "google_vertex"`),
		"gh":     manifestTOML("gh", "openai_chat", `auth_scheme = "github_token"`),
	})
	assembler := app.Assembler{Registry: registry}

	t.Run("bearer", func(t *testing.T) {
		input := app.InvokeInput{
			Provider:    "bearer-auth",
			Model:       "m",
			Credentials: model.Credential{APIKey: testAPIKey},
			Request: protocol.Request{
				Messages: []protocol.Message{{Role: protocol.RoleUser, Content: "hi"}},
			},
		}
		assembly := mustBuild(t, assembler, input)
		assertHeader(t, assembly.ClientConfig.Headers, "Authorization", "Bearer "+testAPIKey)
		if assembly.ClientConfig.APIKey != "" {
			t.Fatalf("ClientConfig.APIKey = %q, want empty for explicit bearer header", assembly.ClientConfig.APIKey)
		}
		request, err := assembly.Adapter.BuildRequest(context.Background(), assembly.Request)
		if err != nil {
			t.Fatalf("build request: %v", err)
		}
		assertHeader(t, request.Header, "Authorization", "Bearer "+testAPIKey)
	})

	t.Run("header with prefix", func(t *testing.T) {
		input := app.InvokeInput{
			Provider:    "header-auth",
			Model:       "m",
			Credentials: model.Credential{APIKey: testAPIKey},
		}
		assembly := mustBuild(t, assembler, input)
		assertHeader(t, assembly.ClientConfig.Headers, "X-Custom-Key", "Token "+testAPIKey)
		if assembly.ClientConfig.Headers.Get("Authorization") != "" {
			t.Fatalf("unexpected Authorization header: %q", assembly.ClientConfig.Headers.Get("Authorization"))
		}
	})

	t.Run("none ignores supplied key", func(t *testing.T) {
		input := app.InvokeInput{
			Provider:    "none-auth",
			Model:       "m",
			Credentials: model.Credential{APIKey: testAPIKey},
		}
		assembly := mustBuild(t, assembler, input)
		if assembly.ClientConfig.Headers.Get("Authorization") != "" {
			t.Fatalf("unexpected Authorization header: %q", assembly.ClientConfig.Headers.Get("Authorization"))
		}
		request, err := assembly.Adapter.BuildRequest(context.Background(), assembly.Request)
		if err != nil {
			t.Fatalf("build request: %v", err)
		}
		if request.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected request Authorization header: %q", request.Header.Get("Authorization"))
		}
	})

	t.Run("none requires no credentials", func(t *testing.T) {
		input := app.InvokeInput{Provider: "none-auth", Model: "m"}
		if _, err := mustResolve(t, assembler, input).Build(input, model.Credential{}); err != nil {
			t.Fatalf("build without credentials: %v", err)
		}
	})

	t.Run("secondary cross-family protocol uses engine-native auth", func(t *testing.T) {
		input := app.InvokeInput{
			Provider:    "secondary-bearer",
			Model:       "m",
			Protocol:    providers.ProtocolAnthropic,
			Credentials: model.Credential{APIKey: testAPIKey},
		}
		assembly := mustBuild(t, assembler, input)
		if assembly.ClientConfig.APIKey != testAPIKey {
			t.Fatalf("ClientConfig.APIKey was not passed to the secondary engine")
		}
		request, err := assembly.Adapter.BuildRequest(context.Background(), assembly.Request)
		if err != nil {
			t.Fatalf("build request: %v", err)
		}
		assertHeader(t, request.Header, "x-api-key", testAPIKey)
		if request.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected Authorization header: %q", request.Header.Get("Authorization"))
		}
	})

	t.Run("missing credentials", func(t *testing.T) {
		for _, provider := range []string{"bearer-auth", "header-auth"} {
			input := app.InvokeInput{Provider: provider, Model: "m"}
			_, err := assembler.Resolve(input)
			if err != nil {
				t.Fatalf("resolve %s: %v", provider, err)
			}
			resolution, _ := assembler.Resolve(input)
			_, buildErr := resolution.Build(input, model.Credential{})
			typed := requireErrorKind(t, buildErr, app.ErrorKindCredentialsMissing)
			if typed.AuthScheme == "" {
				t.Fatal("expected auth scheme on credentials error")
			}
		}
	})

	t.Run("provider-specific auth schemes resolve and build", func(t *testing.T) {
		t.Setenv("VERTEXAI_CREDENTIALS", "")
		t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
		t.Setenv("VERTEXAI_PROJECT", "")
		t.Setenv("VERTEXAI_LOCATION", "")

		for provider, scheme := range map[string]providers.AuthScheme{
			"sigv4":  providers.AuthAWSSigV4,
			"vertex": providers.AuthGoogleVertex,
			"gh":     providers.AuthGitHubToken,
		} {
			input := app.InvokeInput{Provider: provider, Model: "m"}
			resolution, err := assembler.Resolve(input)
			if err != nil {
				t.Fatalf("resolve %s: %v", provider, err)
			}
			if resolution.AuthScheme != scheme {
				t.Fatalf("%s auth scheme = %q, want %q", provider, resolution.AuthScheme, scheme)
			}

			_, buildErr := resolution.Build(input, model.Credential{})
			missing := requireErrorKind(t, buildErr, app.ErrorKindCredentialsMissing)
			if missing.AuthScheme != scheme {
				t.Fatalf("%s missing auth scheme = %q, want %q", provider, missing.AuthScheme, scheme)
			}
		}

		built := map[string]model.Credential{
			"sigv4": {
				AccessKeyID:     "AKIDTEST",
				SecretAccessKey: "secret-key",
				Region:          "eu-west-1",
			},
			"vertex": {
				APIKey: `{"type":"service_account","client_email":"test@example.test","private_key":"pem","project_id":"project-1"}`,
			},
			"gh": {OAuthAccessToken: "github-oauth-token"},
		}
		for provider, cred := range built {
			input := app.InvokeInput{Provider: provider, Model: "m", Credentials: cred}
			resolution := mustResolve(t, assembler, input)
			if _, err := resolution.Build(input, cred); err != nil {
				t.Fatalf("build %s: %v", provider, err)
			}
		}
	})

	t.Run("embedded manifests resolve new auth and keep adapter gate", func(t *testing.T) {
		t.Setenv("VERTEXAI_CREDENTIALS", "")
		t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "")
		t.Setenv("VERTEXAI_PROJECT", "")
		t.Setenv("VERTEXAI_LOCATION", "")
		embedded, err := providers.Load()
		if err != nil {
			t.Fatalf("load embedded manifests: %v", err)
		}
		embeddedAssembler := app.Assembler{Registry: embedded}

		bedrockInput := app.InvokeInput{
			Provider: "bedrock",
			Model:    "m",
			Credentials: model.Credential{
				AccessKeyID:     "AKIDTEST",
				SecretAccessKey: "secret-key",
				Region:          "eu-west-1",
			},
		}
		bedrockAssembly := mustBuild(t, embeddedAssembler, bedrockInput)
		if bedrockAssembly.BaseURL != "https://bedrock-runtime.eu-west-1.amazonaws.com" {
			t.Fatalf("bedrock base URL = %q", bedrockAssembly.BaseURL)
		}

		vertexInput := app.InvokeInput{
			Provider: "vertexai",
			Model:    "m",
			Credentials: model.Credential{
				APIKey: `{"type":"service_account","client_email":"test@example.test","private_key":"pem","project_id":"project-1"}`,
			},
		}
		vertexAssembly := mustBuild(t, embeddedAssembler, vertexInput)
		if vertexAssembly.ClientConfig.APIVersion != "v1beta1" ||
			vertexAssembly.ClientConfig.ModelPathPrefix !=
				"projects/project-1/locations/global/publishers/google" {
			t.Fatalf("vertex config = %#v", vertexAssembly.ClientConfig)
		}

		_, err = embeddedAssembler.Resolve(app.InvokeInput{Provider: "githubcopilot", Model: "m"})
		requireErrorKind(t, err, app.ErrorKindUnsupportedProtocol)
	})
}

func TestBaseURLPriority(t *testing.T) {
	registry := newRegistry(t, map[string]string{
		"prio": manifestTOML(
			"prio",
			"openai_chat",
			strings.Join([]string{
				`supported_protocols = ["openai_chat", "anthropic"]`,
				`default_base_url = "https://default.example.test/v1"`,
				`auth_scheme = "bearer"`,
				`[protocol_base_urls]`,
				`anthropic = "https://secondary.example.test"`,
				`[model_overrides]`,
				`"override-model" = { base_url = "https://override.example.test/v1" }`,
			}, "\n"),
		),
		"nodefault": manifestTOML(
			"nodefault",
			"openai_chat",
			strings.Join([]string{
				`supported_protocols = ["openai_chat", "anthropic"]`,
				`auth_scheme = "bearer"`,
			}, "\n"),
		),
		"ollama-nodefault": manifestTOML(
			"ollama-nodefault",
			"ollama",
			`auth_scheme = "none"`,
		),
	})
	assembler := app.Assembler{Registry: registry}

	cases := []struct {
		name  string
		input app.InvokeInput
		want  string
	}{
		{
			name: "model override beats user base URL",
			input: app.InvokeInput{
				Provider:    "prio",
				Model:       "override-model",
				Credentials: model.Credential{APIKey: testAPIKey, BaseURL: "https://user.example.test"},
			},
			want: "https://override.example.test/v1",
		},
		{
			name: "user base URL beats provider default",
			input: app.InvokeInput{
				Provider:    "prio",
				Model:       "plain",
				Credentials: model.Credential{APIKey: testAPIKey, BaseURL: "https://user.example.test"},
			},
			want: "https://user.example.test",
		},
		{
			name: "provider default",
			input: app.InvokeInput{
				Provider:    "prio",
				Model:       "plain",
				Credentials: model.Credential{APIKey: testAPIKey},
			},
			want: "https://default.example.test/v1",
		},
		{
			name: "protocol_base_urls beats default for secondary protocol",
			input: app.InvokeInput{
				Provider:    "prio",
				Model:       "plain",
				Protocol:    providers.ProtocolAnthropic,
				Credentials: model.Credential{APIKey: testAPIKey},
			},
			want: "https://secondary.example.test",
		},
		{
			name: "engine default when secondary has no mapped base URL",
			input: app.InvokeInput{
				Provider:    "nodefault",
				Model:       "plain",
				Protocol:    providers.ProtocolAnthropic,
				Credentials: model.Credential{APIKey: testAPIKey},
			},
			want: anthropic.DefaultBaseURL,
		},
		{
			name: "engine default when manifest has no base URL",
			input: app.InvokeInput{
				Provider: "ollama-nodefault",
				Model:    "plain",
			},
			want: ollama.DefaultBaseURL,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assembly := mustBuild(t, assembler, tc.input)
			if assembly.BaseURL != tc.want {
				t.Fatalf("base URL = %q, want %q", assembly.BaseURL, tc.want)
			}
		})
	}

	invalidURLs := []string{
		"ftp://host.example/v1",
		"https://user:super-secret-pass@host.example/v1",
		"https://host.example/v1?x=1",
		"https://host.example/v1#frag",
		"://bad",
	}
	for _, rawURL := range invalidURLs {
		input := app.InvokeInput{
			Provider:    "prio",
			Model:       "plain",
			Credentials: model.Credential{APIKey: testAPIKey, BaseURL: rawURL},
		}
		resolution := mustResolve(t, assembler, input)
		_, err := resolution.Build(input, input.Credentials)
		typed := requireErrorKind(t, err, app.ErrorKindInvalidInput)
		if strings.Contains(typed.Message, "super-secret-pass") {
			t.Fatalf("invalid base URL error leaked credentials: %q", typed.Message)
		}
	}
}

func mustResolve(
	t *testing.T,
	assembler app.Assembler,
	input app.InvokeInput,
) *app.Resolution {
	t.Helper()
	resolution, err := assembler.Resolve(input)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	return resolution
}

func mustBuild(
	t *testing.T,
	assembler app.Assembler,
	input app.InvokeInput,
) *app.Assembly {
	t.Helper()
	resolution := mustResolve(t, assembler, input)
	assembly, err := resolution.Build(input, input.Credentials)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	return assembly
}

func assertHeader(t *testing.T, headers http.Header, name, want string) {
	t.Helper()
	if got := headers.Get(name); got != want {
		t.Fatalf("header %s = %q, want %q", name, got, want)
	}
}

func decodeJSONBody(t *testing.T, request *http.Request) map[string]any {
	t.Helper()
	if request.Body == nil {
		t.Fatal("request body is nil")
	}
	defer func() {
		_ = request.Body.Close()
	}()
	data, err := io.ReadAll(request.Body)
	if err != nil {
		t.Fatalf("read request body: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("decode request body %q: %v", string(data), err)
	}
	return decoded
}
