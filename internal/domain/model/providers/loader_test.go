package providers

import (
	"errors"
	"fmt"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func minimalManifest(id string) string {
	return fmt.Sprintf(`id = %q
name = "Example"
protocol = "openai_chat"
auth_scheme = "bearer"

[capabilities]
chat = true
`, id)
}

func TestLoadEmbeddedRegistry(t *testing.T) {
	registry, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if registry.Len() != 92 {
		t.Fatalf("registry.Len() = %d, want 92", registry.Len())
	}

	list := registry.List()
	if len(list) != 92 {
		t.Fatalf("len(registry.List()) = %d, want 92", len(list))
	}
	for i, provider := range list {
		if provider.ID == "" {
			t.Fatalf("provider at index %d has empty ID", i)
		}
		if provider.Name == "" {
			t.Errorf("%s: empty name", provider.ID)
		}
		if !provider.Protocol.IsValid() {
			t.Errorf("%s: invalid protocol %q", provider.ID, provider.Protocol)
		}
		if !provider.AuthScheme.IsValid() {
			t.Errorf("%s: invalid auth_scheme %q", provider.ID, provider.AuthScheme)
		}
		if i > 0 && list[i-1].ID >= provider.ID {
			t.Errorf("List not sorted by ID: %q before %q", list[i-1].ID, provider.ID)
		}
	}
}

func TestRegistryQueryAndCopySemantics(t *testing.T) {
	registry, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if provider, ok := registry.Get("missing-provider"); ok || provider.ID != "" {
		t.Fatalf("Get(missing) = (%+v, %v), want zero value and false", provider, ok)
	}

	openRouter, ok := registry.Get("openrouter")
	if !ok {
		t.Fatal("registry missing openrouter")
	}
	openRouter.ExtraHeaders["X-Mutated"] = "1"
	again, _ := registry.Get("openrouter")
	if _, mutated := again.ExtraHeaders["X-Mutated"]; mutated {
		t.Fatal("ExtraHeaders mutation leaked into the registry")
	}

	github, _ := registry.Get("github")
	if len(github.ErrorMapping) == 0 {
		t.Fatal("github has no error_mapping fixture")
	}
	github.ErrorMapping[0].ErrorType = ErrorProviderBiz
	githubAgain, _ := registry.Get("github")
	if githubAgain.ErrorMapping[0].ErrorType != ErrorInvalidGitHubToken {
		t.Fatal("ErrorMapping mutation leaked into the registry")
	}

	copilot, _ := registry.Get("githubcopilot")
	if len(copilot.SupportedProtocols) == 0 {
		t.Fatal("githubcopilot has no supported_protocols fixture")
	}
	copilot.SupportedProtocols[0] = ProtocolOllama
	copilotAgain, _ := registry.Get("githubcopilot")
	if copilotAgain.SupportedProtocols[0] == ProtocolOllama {
		t.Fatal("SupportedProtocols mutation leaked into the registry")
	}

	deepseek, _ := registry.Get("deepseek")
	deepseek.ProtocolBaseURLs[ProtocolAnthropic] = "https://mutated.example"
	deepseekAgain, _ := registry.Get("deepseek")
	if deepseekAgain.ProtocolBaseURLs[ProtocolAnthropic] != "https://api.deepseek.com/anthropic" {
		t.Fatal("ProtocolBaseURLs mutation leaked into the registry")
	}

	chatGPT, _ := registry.Get("chatgpt")
	override := chatGPT.ModelOverrides["gpt-5.6-luna"]
	override.ExtraHeaders["x-openai-internal-codex-responses-lite"] = "false"
	chatGPT.ModelOverrides["gpt-5.6-luna"] = override
	chatGPTAgain, _ := registry.Get("chatgpt")
	if chatGPTAgain.ModelOverrides["gpt-5.6-luna"].ExtraHeaders["x-openai-internal-codex-responses-lite"] != "true" {
		t.Fatal("ModelOverrides mutation leaked into the registry")
	}

	list := registry.List()
	list[0].Name = "mutated"
	if registry.List()[0].Name == "mutated" {
		t.Fatal("List mutation leaked into the registry")
	}

	ids := registry.IDs()
	ids[0] = "mutated"
	if registry.IDs()[0] == "mutated" {
		t.Fatal("IDs mutation leaked into the registry")
	}
}

func TestNilRegistryQueries(t *testing.T) {
	var registry *Registry
	if _, ok := registry.Get("openai"); ok {
		t.Error("nil Registry.Get returned ok")
	}
	if got := registry.List(); got != nil {
		t.Errorf("nil Registry.List() = %v, want nil", got)
	}
	if got := registry.IDs(); got != nil {
		t.Errorf("nil Registry.IDs() = %v, want nil", got)
	}
	if got := registry.Len(); got != 0 {
		t.Errorf("nil Registry.Len() = %d, want 0", got)
	}
}

func TestLoadFSRejectsEmptyFilesystem(t *testing.T) {
	_, err := LoadFS(fstest.MapFS{})
	if err == nil {
		t.Fatal("LoadFS(empty) succeeded, want error")
	}
	if !strings.Contains(err.Error(), "no *.toml provider manifests found") {
		t.Fatalf("LoadFS(empty) error = %v", err)
	}
}

func TestLoadFSSortsByID(t *testing.T) {
	fsys := fstest.MapFS{
		"zeta.toml":  {Data: []byte(minimalManifest("zeta"))},
		"alpha.toml": {Data: []byte(minimalManifest("alpha"))},
	}
	registry, err := LoadFS(fsys)
	if err != nil {
		t.Fatalf("LoadFS() error = %v", err)
	}
	if got, want := registry.IDs(), []string{"alpha", "zeta"}; !slices.Equal(got, want) {
		t.Fatalf("registry.IDs() = %v, want %v", got, want)
	}
}

func TestLoadFSRejectsDuplicateID(t *testing.T) {
	fsys := fstest.MapFS{
		"alpha.toml": {Data: []byte(minimalManifest("dup"))},
		"beta.toml":  {Data: []byte(minimalManifest("dup"))},
	}
	_, err := LoadFS(fsys)
	if err == nil {
		t.Fatal("LoadFS() accepted duplicate IDs")
	}
	var manifestErr *Error
	if !errors.As(err, &manifestErr) {
		t.Fatalf("error type = %T, want *Error: %v", err, err)
	}
	if manifestErr.File != "beta.toml" {
		t.Errorf("Error.File = %q, want %q", manifestErr.File, "beta.toml")
	}
	if manifestErr.Key != "id" {
		t.Errorf("Error.Key = %q, want %q", manifestErr.Key, "id")
	}
	if !strings.Contains(manifestErr.Error(), "duplicate provider id") {
		t.Errorf("error message = %q, want duplicate provider id", manifestErr.Error())
	}
}

func TestLoadFSRejectsFilenameMismatch(t *testing.T) {
	fsys := fstest.MapFS{
		"alpha.toml": {Data: []byte(minimalManifest("beta"))},
	}
	_, err := LoadFS(fsys)
	if err == nil {
		t.Fatal("LoadFS() accepted mismatched filename")
	}
	var manifestErr *Error
	if !errors.As(err, &manifestErr) {
		t.Fatalf("error type = %T, want *Error: %v", err, err)
	}
	if manifestErr.File != "alpha.toml" {
		t.Errorf("Error.File = %q, want %q", manifestErr.File, "alpha.toml")
	}
	if manifestErr.Key != "id" {
		t.Errorf("Error.Key = %q, want %q", manifestErr.Key, "id")
	}
	if !strings.Contains(manifestErr.Error(), "must match filename stem") {
		t.Errorf("error message = %q, want filename mismatch", manifestErr.Error())
	}
}

func TestParseMatchesEmbeddedManifest(t *testing.T) {
	data, err := fs.ReadFile(embeddedManifests, "openai.toml")
	if err != nil {
		t.Fatalf("read embedded openai.toml: %v", err)
	}
	parsed, err := Parse("openai.toml", data)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}

	registry, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	want, ok := registry.Get("openai")
	if !ok {
		t.Fatal("registry missing openai")
	}
	if !reflect.DeepEqual(parsed, want) {
		t.Fatalf("Parse() = %+v, want %+v", parsed, want)
	}

	// Parse must also enforce filename/id agreement and suffix checks.
	if _, err := Parse("other.toml", data); err == nil {
		t.Fatal("Parse() accepted an ID that does not match the filename")
	}
	if _, err := Parse("openai.json", data); err == nil {
		t.Fatal("Parse() accepted a non-main TOML filename")
	}
	if _, err := Parse("dir/openai.toml", data); err != nil {
		t.Fatalf("Parse() rejected a path-bearing filename: %v", err)
	}
}

func TestParseRejectsUnknownFields(t *testing.T) {
	tests := []struct {
		name     string
		data     string
		wantKey  string
		contains string
	}{
		{
			name: "top-level",
			data: `id = "alpha"
name = "Example"
protocol = "openai_chat"
auth_scheme = "bearer"
unexpected = true

[capabilities]
chat = true
`,
			wantKey:  "unexpected",
			contains: "unknown field",
		},
		{
			name: "nested capabilities",
			data: `id = "alpha"
name = "Example"
protocol = "openai_chat"
auth_scheme = "bearer"

[capabilities]
chat = true
unexpected = true
`,
			wantKey:  "capabilities.unexpected",
			contains: "unknown field",
		},
		{
			name: "model override field",
			data: `id = "alpha"
name = "Example"
protocol = "openai_chat"
auth_scheme = "bearer"

[model_overrides]
"model-a" = { base_url = "https://api.example.com/v1", unexpected = true }

[capabilities]
chat = true
`,
			wantKey:  "model_overrides.model-a.unexpected",
			contains: "unknown field",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse("alpha.toml", []byte(tt.data))
			if err == nil {
				t.Fatal("Parse() accepted an unknown field")
			}
			var manifestErr *Error
			if !errors.As(err, &manifestErr) {
				t.Fatalf("error type = %T, want *Error: %v", err, err)
			}
			if manifestErr.File != "alpha.toml" {
				t.Errorf("Error.File = %q, want %q", manifestErr.File, "alpha.toml")
			}
			if manifestErr.Key != tt.wantKey {
				t.Errorf("Error.Key = %q, want %q", manifestErr.Key, tt.wantKey)
			}
			if !strings.Contains(manifestErr.Error(), tt.contains) {
				t.Errorf("error message = %q, want %q", manifestErr.Error(), tt.contains)
			}
		})
	}
}

func TestParseReportsDecodeLocation(t *testing.T) {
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
	if manifestErr.File != "alpha.toml" {
		t.Errorf("Error.File = %q, want %q", manifestErr.File, "alpha.toml")
	}
	if manifestErr.Line != 7 {
		t.Errorf("Error.Line = %d, want 7", manifestErr.Line)
	}
	if manifestErr.Key != "capabilities.chat" {
		t.Errorf("Error.Key = %q, want %q", manifestErr.Key, "capabilities.chat")
	}
	if !strings.Contains(manifestErr.Error(), "line 7") {
		t.Errorf("error message = %q, want line 7", manifestErr.Error())
	}
}

func TestParseReportsSyntaxErrorLocation(t *testing.T) {
	data := "id = \"alpha\"\nname = \"Example\"\nprotocol = \n"
	_, err := Parse("alpha.toml", []byte(data))
	if err == nil {
		t.Fatal("Parse() accepted malformed TOML")
	}
	var manifestErr *Error
	if !errors.As(err, &manifestErr) {
		t.Fatalf("error type = %T, want *Error: %v", err, err)
	}
	if manifestErr.File != "alpha.toml" {
		t.Errorf("Error.File = %q, want %q", manifestErr.File, "alpha.toml")
	}
	if manifestErr.Line != 3 {
		t.Errorf("Error.Line = %d, want 3", manifestErr.Line)
	}
	if manifestErr.Key != "protocol" {
		t.Errorf("Error.Key = %q, want %q", manifestErr.Key, "protocol")
	}
	if !strings.Contains(manifestErr.Error(), "alpha.toml:3") {
		t.Errorf("error message = %q, want filename and line", manifestErr.Error())
	}
}

func TestErrorFormatting(t *testing.T) {
	err := &Error{File: "alpha.toml", Line: 3, Key: "protocol", Err: errors.New("invalid protocol")}
	got := err.Error()
	if !strings.Contains(got, "alpha.toml:3") {
		t.Errorf("Error() = %q, want file and line", got)
	}
	if !strings.Contains(got, `key "protocol"`) {
		t.Errorf("Error() = %q, want key", got)
	}
	if !errors.Is(err, err.Err) {
		t.Errorf("Error does not unwrap to its cause")
	}
}
