package providers

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func manifestWith(topLevel string) string {
	extra := ""
	if topLevel != "" {
		extra = topLevel + "\n"
	}
	return fmt.Sprintf(`id = "alpha"
name = "Example"
protocol = "openai_chat"
auth_scheme = "bearer"
%s
[capabilities]
chat = true
`, extra)
}

func TestParseAcceptsAllOptionalFields(t *testing.T) {
	data := `id = "alpha"
name = "Alpha"
protocol = "openai_chat"
supported_protocols = ["openai_chat", "anthropic"]
default_base_url = "https://api.example.com/v1"
auth_scheme = "header"
auth_header = "X-Api-Key"
auth_prefix = "Key "

[protocol_base_urls]
anthropic = "https://api.example.com/anthropic"

[extra_headers]
"X-Custom" = "value"

[model_overrides]
"model-a" = { base_url = "https://api.example.com/v2", api_mode = "responses", stream = false, drop_params = ["temperature"], extra_headers = { "X-Model" = "1" } }

[[error_mapping]]
http_status = 401
error_type = "invalid_api_key"

[[error_mapping]]
code = "rate_limit"
message_contains = "slow down"
error_type = "rate_limit_exceeded"

[capabilities]
chat = true
streaming = true
tools = true
`
	provider, err := Parse("alpha.toml", []byte(data))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if provider.DefaultBaseURL != "https://api.example.com/v1" {
		t.Errorf("default_base_url = %q", provider.DefaultBaseURL)
	}
	if provider.AuthScheme != AuthHeader || provider.AuthHeader != "X-Api-Key" || provider.AuthPrefix != "Key " {
		t.Errorf("auth = %q/%q/%q", provider.AuthScheme, provider.AuthHeader, provider.AuthPrefix)
	}
	if provider.ProtocolBaseURLs[ProtocolAnthropic] != "https://api.example.com/anthropic" {
		t.Errorf("protocol_base_urls = %v", provider.ProtocolBaseURLs)
	}
	if provider.ExtraHeaders["X-Custom"] != "value" {
		t.Errorf("extra_headers = %v", provider.ExtraHeaders)
	}
	override, ok := provider.ModelOverrides["model-a"]
	if !ok {
		t.Fatal("model override model-a missing")
	}
	if override.Stream == nil || *override.Stream {
		t.Errorf("model override stream = %v, want false", override.Stream)
	}
	if override.APIMode != APIModeResponses || override.BaseURL != "https://api.example.com/v2" {
		t.Errorf("model override = %+v", override)
	}
	if len(override.DropParams) != 1 || override.DropParams[0] != "temperature" {
		t.Errorf("model override drop_params = %v", override.DropParams)
	}
	if override.ExtraHeaders["X-Model"] != "1" {
		t.Errorf("model override extra_headers = %v", override.ExtraHeaders)
	}
	if len(provider.ErrorMapping) != 2 {
		t.Fatalf("len(error_mapping) = %d, want 2", len(provider.ErrorMapping))
	}
	if provider.ErrorMapping[0].HTTPStatus != 401 || provider.ErrorMapping[0].ErrorType != ErrorInvalidAPIKey {
		t.Errorf("error_mapping[0] = %+v", provider.ErrorMapping[0])
	}
	if provider.ErrorMapping[1].Code != "rate_limit" ||
		provider.ErrorMapping[1].MessageContains != "slow down" ||
		provider.ErrorMapping[1].ErrorType != ErrorRateLimitExceeded {
		t.Errorf("error_mapping[1] = %+v", provider.ErrorMapping[1])
	}
}

func TestParseRejectsInvalidManifests(t *testing.T) {
	tests := []struct {
		name     string
		file     string
		data     string
		wantKey  string
		contains string
	}{
		{
			name: "missing id",
			data: `name = "Example"
protocol = "openai_chat"
auth_scheme = "bearer"

[capabilities]
chat = true
`,
			wantKey:  "id",
			contains: "is required",
		},
		{
			name:     "uppercase id",
			data:     strings.Replace(manifestWith(""), `id = "alpha"`, `id = "Alpha"`, 1),
			wantKey:  "id",
			contains: "invalid provider id",
		},
		{
			name:     "filename mismatch",
			file:     "beta.toml",
			data:     manifestWith(""),
			wantKey:  "id",
			contains: "must match filename stem",
		},
		{
			name: "missing name",
			data: `id = "alpha"
protocol = "openai_chat"
auth_scheme = "bearer"

[capabilities]
chat = true
`,
			wantKey:  "name",
			contains: "is required",
		},
		{
			name:     "name surrounding whitespace",
			data:     strings.Replace(manifestWith(""), `name = "Example"`, `name = " Example "`, 1),
			wantKey:  "name",
			contains: "leading or trailing whitespace",
		},
		{
			name:     "name control character",
			data:     strings.Replace(manifestWith(""), `name = "Example"`, `name = "Exa\u0001mple"`, 1),
			wantKey:  "name",
			contains: "control characters",
		},
		{
			name: "missing protocol",
			data: `id = "alpha"
name = "Example"
auth_scheme = "bearer"

[capabilities]
chat = true
`,
			wantKey:  "protocol",
			contains: "invalid protocol",
		},
		{
			name:     "invalid protocol",
			data:     strings.Replace(manifestWith(""), `protocol = "openai_chat"`, `protocol = "openai"`, 1),
			wantKey:  "protocol",
			contains: "invalid protocol",
		},
		{
			name:     "adapter protocol without adapter",
			data:     strings.Replace(manifestWith(""), `protocol = "openai_chat"`, `protocol = "adapter"`, 1),
			wantKey:  "adapter",
			contains: "is required",
		},
		{
			name:     "adapter on non-adapter protocol",
			data:     manifestWith(`adapter = "custom"`),
			wantKey:  "adapter",
			contains: "only allowed",
		},
		{
			name: "adapter invalid identifier",
			data: `id = "alpha"
name = "Example"
protocol = "adapter"
adapter = "Bad-Adapter"
auth_scheme = "none"

[capabilities]
image_generation = true
`,
			wantKey:  "adapter",
			contains: "invalid adapter",
		},
		{
			name:     "supported protocols missing primary",
			data:     manifestWith(`supported_protocols = ["anthropic"]`),
			wantKey:  "supported_protocols",
			contains: "must include primary protocol",
		},
		{
			name:     "duplicate supported protocol",
			data:     manifestWith(`supported_protocols = ["openai_chat", "openai_chat"]`),
			wantKey:  "supported_protocols[1]",
			contains: "duplicate protocol",
		},
		{
			name:     "invalid supported protocol",
			data:     manifestWith(`supported_protocols = ["openai_chat", "bogus"]`),
			wantKey:  "supported_protocols[1]",
			contains: "invalid protocol",
		},
		{
			name:     "adapter inside supported protocols",
			data:     manifestWith(`supported_protocols = ["openai_chat", "adapter"]`),
			wantKey:  "supported_protocols[1]",
			contains: "only valid as the primary",
		},
		{
			name:     "base URL ftp scheme",
			data:     manifestWith(`default_base_url = "ftp://api.example.com/v1"`),
			wantKey:  "default_base_url",
			contains: "scheme must be http or https",
		},
		{
			name:     "base URL relative",
			data:     manifestWith(`default_base_url = "api.example.com/v1"`),
			wantKey:  "default_base_url",
			contains: "scheme must be http or https",
		},
		{
			name:     "base URL missing host",
			data:     manifestWith(`default_base_url = "https://"`),
			wantKey:  "default_base_url",
			contains: "host is required",
		},
		{
			name:     "base URL with userinfo",
			data:     manifestWith(`default_base_url = "https://user:pass@api.example.com/v1"`),
			wantKey:  "default_base_url",
			contains: "userinfo is not allowed",
		},
		{
			name:     "base URL with query",
			data:     manifestWith(`default_base_url = "https://api.example.com/v1?key=1"`),
			wantKey:  "default_base_url",
			contains: "query and fragment are not allowed",
		},
		{
			name:     "base URL with fragment",
			data:     manifestWith(`default_base_url = "https://api.example.com/v1#frag"`),
			wantKey:  "default_base_url",
			contains: "query and fragment are not allowed",
		},
		{
			name:     "base URL with space",
			data:     manifestWith(`default_base_url = "https://api.example.com/a b"`),
			wantKey:  "default_base_url",
			contains: "whitespace or control characters",
		},
		{
			name:     "base URL invalid port",
			data:     manifestWith(`default_base_url = "https://api.example.com:bad/v1"`),
			wantKey:  "default_base_url",
			contains: "invalid URL",
		},
		{
			name:     "protocol base URLs invalid key",
			data:     manifestWith("") + "\n[protocol_base_urls]\nbogus = \"https://api.example.com\"\n",
			wantKey:  "protocol_base_urls.bogus",
			contains: "invalid protocol key",
		},
		{
			name:     "protocol base URLs undeclared protocol",
			data:     manifestWith("") + "\n[protocol_base_urls]\nanthropic = \"https://api.example.com\"\n",
			wantKey:  "protocol_base_urls.anthropic",
			contains: "not declared",
		},
		{
			name: "protocol base URLs invalid URL",
			data: manifestWith(`supported_protocols = ["openai_chat", "anthropic"]`) +
				"\n[protocol_base_urls]\nanthropic = \"not-a-url\"\n",
			wantKey:  "protocol_base_urls.anthropic",
			contains: "scheme must be http or https",
		},
		{
			name: "primary protocol base URL mismatch",
			data: manifestWith(`supported_protocols = ["openai_chat", "anthropic"]
default_base_url = "https://api.example.com/v1"`) +
				"\n[protocol_base_urls]\nopenai_chat = \"https://api.example.com/other\"\n",
			wantKey:  "protocol_base_urls.openai_chat",
			contains: "must match default_base_url",
		},
		{
			name:     "invalid auth scheme",
			data:     strings.Replace(manifestWith(""), `auth_scheme = "bearer"`, `auth_scheme = "basic"`, 1),
			wantKey:  "auth_scheme",
			contains: "invalid auth scheme",
		},
		{
			name:     "missing auth scheme",
			data:     strings.Replace(manifestWith(""), `auth_scheme = "bearer"`+"\n", "", 1),
			wantKey:  "auth_scheme",
			contains: "invalid auth scheme",
		},
		{
			name:     "header auth without header",
			data:     strings.Replace(manifestWith(""), `auth_scheme = "bearer"`, `auth_scheme = "header"`, 1),
			wantKey:  "auth_header",
			contains: "is required",
		},
		{
			name:     "bearer auth with header",
			data:     manifestWith(`auth_header = "x-api-key"`),
			wantKey:  "auth_header",
			contains: "only allowed",
		},
		{
			name: "header auth invalid header name",
			data: strings.Replace(
				manifestWith(`auth_header = "bad header"`),
				`auth_scheme = "bearer"`,
				`auth_scheme = "header"`,
				1,
			),
			wantKey:  "auth_header",
			contains: "invalid header name",
		},
		{
			name: "header auth prefix control character",
			data: strings.Replace(
				manifestWith(`auth_header = "Authorization"
auth_prefix = "Key\n"`),
				`auth_scheme = "bearer"`,
				`auth_scheme = "header"`,
				1,
			),
			wantKey:  "auth_prefix",
			contains: "control characters",
		},
		{
			name:     "extra headers invalid name",
			data:     manifestWith("") + "\n[extra_headers]\n\"bad header\" = \"value\"\n",
			wantKey:  "extra_headers.bad header",
			contains: "invalid header name",
		},
		{
			name:     "extra headers control character",
			data:     manifestWith("") + "\n[extra_headers]\n\"X-Test\" = \"line\\nbreak\"\n",
			wantKey:  "extra_headers.X-Test",
			contains: "control characters",
		},
		{
			name:     "empty model override",
			data:     manifestWith("") + "\n[model_overrides]\n\"model-a\" = {}\n",
			wantKey:  "model_overrides[\"model-a\"]",
			contains: "at least one override field",
		},
		{
			name:     "model override invalid base URL",
			data:     manifestWith("") + "\n[model_overrides]\n\"model-a\" = { base_url = \"ftp://api.example.com\" }\n",
			wantKey:  "model_overrides[\"model-a\"].base_url",
			contains: "scheme must be http or https",
		},
		{
			name:     "model override invalid api mode",
			data:     manifestWith("") + "\n[model_overrides]\n\"model-a\" = { api_mode = \"chat\" }\n",
			wantKey:  "model_overrides[\"model-a\"].api_mode",
			contains: "invalid api_mode",
		},
		{
			name:     "model override duplicate drop param",
			data:     manifestWith("") + "\n[model_overrides]\n\"model-a\" = { drop_params = [\"temperature\", \"temperature\"] }\n",
			wantKey:  "model_overrides[\"model-a\"].drop_params[1]",
			contains: "duplicate parameter",
		},
		{
			name:     "model override empty drop param",
			data:     manifestWith("") + "\n[model_overrides]\n\"model-a\" = { drop_params = [\"\"] }\n",
			wantKey:  "model_overrides[\"model-a\"].drop_params[0]",
			contains: "parameter name must be non-empty",
		},
		{
			name:     "model override invalid header",
			data:     manifestWith("") + "\n[model_overrides]\n\"model-a\" = { extra_headers = { \"bad header\" = \"1\" } }\n",
			wantKey:  "model_overrides[\"model-a\"].extra_headers.bad header",
			contains: "invalid header name",
		},
		{
			name:     "error mapping invalid error type",
			data:     manifestWith("") + "\n[[error_mapping]]\nhttp_status = 401\nerror_type = \"nope\"\n",
			wantKey:  "error_mapping[0].error_type",
			contains: "invalid error_type",
		},
		{
			name:     "error mapping invalid status",
			data:     manifestWith("") + "\n[[error_mapping]]\nhttp_status = 99\nerror_type = \"invalid_api_key\"\n",
			wantKey:  "error_mapping[0].http_status",
			contains: "between 100 and 599",
		},
		{
			name:     "error mapping missing selector",
			data:     manifestWith("") + "\n[[error_mapping]]\nerror_type = \"invalid_api_key\"\n",
			wantKey:  "error_mapping[0]",
			contains: "must set at least one",
		},
		{
			name:     "error mapping message control character",
			data:     manifestWith("") + "\n[[error_mapping]]\nmessage_contains = \"a\\u0001b\"\nerror_type = \"invalid_api_key\"\n",
			wantKey:  "error_mapping[0].message_contains",
			contains: "control characters",
		},
		{
			name: "capabilities all false",
			data: `id = "alpha"
name = "Example"
protocol = "openai_chat"
auth_scheme = "bearer"

[capabilities]
chat = false
`,
			wantKey:  "capabilities",
			contains: "at least one capability",
		},
		{
			name: "streaming without chat",
			data: `id = "alpha"
name = "Example"
protocol = "openai_chat"
auth_scheme = "bearer"

[capabilities]
chat = false
streaming = true
`,
			wantKey:  "capabilities.streaming",
			contains: "requires capabilities.chat",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := tt.file
			if file == "" {
				file = "alpha.toml"
			}
			_, err := Parse(file, []byte(tt.data))
			if err == nil {
				t.Fatal("Parse() accepted an invalid manifest")
			}
			var manifestErr *Error
			if !errors.As(err, &manifestErr) {
				t.Fatalf("error type = %T, want *Error: %v", err, err)
			}
			if manifestErr.Key != tt.wantKey {
				t.Errorf("Error.Key = %q, want %q\nfull error: %v", manifestErr.Key, tt.wantKey, manifestErr)
			}
			if !strings.Contains(manifestErr.Error(), tt.contains) {
				t.Errorf("error message = %q, want substring %q", manifestErr.Error(), tt.contains)
			}
		})
	}
}

func TestTypeErrorIncludesDecodeLocation(t *testing.T) {
	data := `id = "alpha"
name = "Example"
protocol = "openai_chat"
auth_scheme = "bearer"

[capabilities]
chat = "yes"
`
	_, err := Parse("alpha.toml", []byte(data))
	if err == nil {
		t.Fatal("Parse() accepted a mistyped capability")
	}
	var manifestErr *Error
	if !errors.As(err, &manifestErr) {
		t.Fatalf("error type = %T, want *Error: %v", err, err)
	}
	if manifestErr.Line != 7 {
		t.Errorf("Error.Line = %d, want 7", manifestErr.Line)
	}
	if manifestErr.Key != "capabilities.chat" {
		t.Errorf("Error.Key = %q, want %q", manifestErr.Key, "capabilities.chat")
	}
	if !strings.Contains(manifestErr.Error(), "incompatible types") {
		t.Errorf("error = %q, want incompatible types", manifestErr.Error())
	}
}
