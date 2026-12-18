package providers

import (
	"slices"
	"testing"
)

type baselineProvider struct {
	ID   string
	Dir  string
	Name string
}

// baselineProviders is the frozen provider list from LobeHub commit
// 5270b46b30a: every directory under packages/model-runtime/src/providers/
// except utils/, paired with its canonical model-bank ID and display name.
var baselineProviders = []baselineProvider{
	{ID: "ai21", Dir: "ai21", Name: "Ai21Labs"},
	{ID: "ai302", Dir: "ai302", Name: "302.AI"},
	{ID: "ai360", Dir: "ai360", Name: "360 AI"},
	{ID: "aihubmix", Dir: "aihubmix", Name: "AIHubMix"},
	{ID: "akashchat", Dir: "akashchat", Name: "AkashChat"},
	{ID: "antgroup", Dir: "antgroup", Name: "AntGroup"},
	{ID: "anthropic", Dir: "anthropic", Name: "Anthropic"},
	{ID: "azure", Dir: "azureOpenai", Name: "Azure OpenAI"},
	{ID: "azureai", Dir: "azureai", Name: "Azure AI"},
	{ID: "baichuan", Dir: "baichuan", Name: "Baichuan"},
	{ID: "bailiancodingplan", Dir: "bailianCodingPlan", Name: "Aliyun Bailian Coding Plan"},
	{ID: "bedrock", Dir: "bedrock", Name: "Bedrock"},
	{ID: "bfl", Dir: "bfl", Name: "Black Forest Labs"},
	{ID: "cerebras", Dir: "cerebras", Name: "Cerebras"},
	{ID: "chatgpt", Dir: "chatGPT", Name: "ChatGPT"},
	{ID: "cloudflare", Dir: "cloudflare", Name: "Cloudflare Workers AI"},
	{ID: "cohere", Dir: "cohere", Name: "Cohere"},
	{ID: "cometapi", Dir: "cometapi", Name: "CometAPI"},
	{ID: "comfyui", Dir: "comfyui", Name: "ComfyUI"},
	{ID: "deepseek", Dir: "deepseek", Name: "DeepSeek"},
	{ID: "doubaospeech", Dir: "doubaospeech", Name: "Doubao Speech"},
	{ID: "elevenlabs", Dir: "elevenlabs", Name: "ElevenLabs"},
	{ID: "fal", Dir: "fal", Name: "Fal"},
	{ID: "fireworksai", Dir: "fireworksai", Name: "Fireworks AI"},
	{ID: "fishaudio", Dir: "fishaudio", Name: "Fish Audio"},
	{ID: "giteeai", Dir: "giteeai", Name: "Gitee AI"},
	{ID: "github", Dir: "github", Name: "GitHub"},
	{ID: "githubcopilot", Dir: "githubCopilot", Name: "GitHub Copilot"},
	{ID: "glmcodingplan", Dir: "glmCodingPlan", Name: "GLM Coding Plan"},
	{ID: "google", Dir: "google", Name: "Google"},
	{ID: "groq", Dir: "groq", Name: "Groq"},
	{ID: "higress", Dir: "higress", Name: "Higress"},
	{ID: "huggingface", Dir: "huggingface", Name: "HuggingFace"},
	{ID: "hunyuan", Dir: "hunyuan", Name: "Hunyuan"},
	{ID: "infiniai", Dir: "infiniai", Name: "InfiniAI"},
	{ID: "internlm", Dir: "internlm", Name: "InternLM"},
	{ID: "jina", Dir: "jina", Name: "Jina AI"},
	{ID: "kimicodingplan", Dir: "kimiCodingPlan", Name: "Kimi Code"},
	{ID: "lmstudio", Dir: "lmstudio", Name: "LM Studio"},
	{ID: "lobebase", Dir: "lobebase", Name: "LobeBase"},
	{ID: "lobehub", Dir: "lobehub", Name: "LobeHub"},
	{ID: "longcat", Dir: "longcat", Name: "LongCat"},
	{ID: "magpie", Dir: "magpie", Name: "magpie"},
	{ID: "meta", Dir: "meta", Name: "Meta"},
	{ID: "minimax", Dir: "minimax", Name: "Minimax"},
	{ID: "minimaxcodingplan", Dir: "minimaxCodingPlan", Name: "MiniMax Token Plan"},
	{ID: "mistral", Dir: "mistral", Name: "Mistral"},
	{ID: "modelscope", Dir: "modelscope", Name: "ModelScope"},
	{ID: "moonshot", Dir: "moonshot", Name: "Moonshot"},
	{ID: "nebius", Dir: "nebius", Name: "Nebius"},
	{ID: "newapi", Dir: "newapi", Name: "New API"},
	{ID: "novita", Dir: "novita", Name: "Novita"},
	{ID: "nvidia", Dir: "nvidia", Name: "Nvidia"},
	{ID: "ollama", Dir: "ollama", Name: "Ollama"},
	{ID: "ollamacloud", Dir: "ollamacloud", Name: "Ollama Cloud"},
	{ID: "openai", Dir: "openai", Name: "OpenAI"},
	{ID: "opencodecodingplan", Dir: "opencodeCodingPlan", Name: "OpenCode Go"},
	{ID: "opencodezen", Dir: "opencodeZen", Name: "OpenCode Zen"},
	{ID: "openrouter", Dir: "openrouter", Name: "OpenRouter"},
	{ID: "perplexity", Dir: "perplexity", Name: "Perplexity"},
	{ID: "ppio", Dir: "ppio", Name: "PPIO"},
	{ID: "qiniu", Dir: "qiniu", Name: "Qiniu"},
	{ID: "qwen", Dir: "qwen", Name: "Aliyun Bailian"},
	{ID: "replicate", Dir: "replicate", Name: "Replicate"},
	{ID: "sambanova", Dir: "sambanova", Name: "SambaNova"},
	{ID: "search1api", Dir: "search1api", Name: "Search1API"},
	{ID: "sensenova", Dir: "sensenova", Name: "SenseNova"},
	{ID: "siliconcloud", Dir: "siliconcloud", Name: "SiliconCloud"},
	{ID: "spark", Dir: "spark", Name: "Spark"},
	{ID: "stepfun", Dir: "stepfun", Name: "Stepfun"},
	{ID: "straico", Dir: "straico", Name: "Straico"},
	{ID: "streamlake", Dir: "streamlake", Name: "StreamLake"},
	{ID: "supergrok", Dir: "superGrok", Name: "SuperGrok"},
	{ID: "taichu", Dir: "taichu", Name: "Taichu"},
	{ID: "tencentcloud", Dir: "tencentcloud", Name: "TencentCloud"},
	{ID: "togetherai", Dir: "togetherai", Name: "Together AI"},
	{ID: "typesafe", Dir: "typesafe", Name: "TypeSafe"},
	{ID: "unsloth", Dir: "unsloth", Name: "Unsloth"},
	{ID: "upstage", Dir: "upstage", Name: "Upstage"},
	{ID: "v0", Dir: "v0", Name: "Vercel (v0)"},
	{ID: "vercelaigateway", Dir: "vercelaigateway", Name: "Vercel AI Gateway"},
	{ID: "vertexai", Dir: "vertexai", Name: "Vertex AI"},
	{ID: "vllm", Dir: "vllm", Name: "vLLM"},
	{ID: "volcengine", Dir: "volcengine", Name: "Volcengine"},
	{ID: "volcenginecodingplan", Dir: "volcengineCodingPlan", Name: "Volcengine Coding Plan"},
	{ID: "wenxin", Dir: "wenxin", Name: "Wenxin"},
	{ID: "xai", Dir: "xai", Name: "xAI"},
	{ID: "xiaomimimo", Dir: "xiaomimimo", Name: "Xiaomi MiMo"},
	{ID: "xinference", Dir: "xinference", Name: "Xinference"},
	{ID: "zenmux", Dir: "zenmux", Name: "ZenMux"},
	{ID: "zeroone", Dir: "zeroone", Name: "01.AI"},
	{ID: "zhipu", Dir: "zhipu", Name: "ZhiPu"},
}

func TestGoldenProviderListMatchesBaseline(t *testing.T) {
	if len(baselineProviders) != 92 {
		t.Fatalf("baseline provider list has %d entries, want 92", len(baselineProviders))
	}

	wantIDs := make([]string, 0, len(baselineProviders))
	wantNames := make(map[string]string, len(baselineProviders))
	dirs := make(map[string]struct{}, len(baselineProviders))
	for _, provider := range baselineProviders {
		if provider.Dir == "utils" {
			t.Fatalf("utils is a shared helper directory, not a provider")
		}
		if _, duplicate := dirs[provider.Dir]; duplicate {
			t.Fatalf("duplicate baseline directory %q", provider.Dir)
		}
		dirs[provider.Dir] = struct{}{}
		if _, duplicate := wantNames[provider.ID]; duplicate {
			t.Fatalf("duplicate baseline provider id %q", provider.ID)
		}
		wantIDs = append(wantIDs, provider.ID)
		wantNames[provider.ID] = provider.Name
	}
	slices.Sort(wantIDs)

	registry, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if registry.Len() != 92 {
		t.Fatalf("registry.Len() = %d, want 92", registry.Len())
	}
	if got := registry.IDs(); !slices.Equal(got, wantIDs) {
		t.Fatalf("registry IDs do not match the baseline list\ngot:  %v\nwant: %v", got, wantIDs)
	}
	if _, exists := registry.Get("utils"); exists {
		t.Fatalf("registry contains non-provider utils entry")
	}

	for _, baseline := range baselineProviders {
		provider, ok := registry.Get(baseline.ID)
		if !ok {
			t.Fatalf("registry missing baseline provider %q (directory %s)", baseline.ID, baseline.Dir)
		}
		if provider.Name != baseline.Name {
			t.Errorf("%s: name = %q, want %q", baseline.ID, provider.Name, baseline.Name)
		}
	}
}

func TestGoldenProtocolClassification(t *testing.T) {
	registry, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	adapters := map[string]string{
		"bfl":           "bfl_image",
		"cloudflare":    "cloudflare_workers_ai",
		"comfyui":       "comfyui",
		"doubaospeech":  "doubao_speech",
		"elevenlabs":    "elevenlabs_speech",
		"fal":           "fal",
		"fishaudio":     "fishaudio_speech",
		"githubcopilot": "github_copilot",
		"lobehub":       "lobehub_router",
		"replicate":     "replicate",
		"typesafe":      "systemone",
	}
	expected := map[Protocol][]string{
		ProtocolAdapter:         nil,
		ProtocolAnthropic:       {"anthropic", "kimicodingplan"},
		ProtocolBedrock:         {"bedrock"},
		ProtocolGemini:          {"google", "vertexai"},
		ProtocolOllama:          {"ollama"},
		ProtocolOpenAIResponses: {"chatgpt", "meta", "supergrok", "xai"},
	}
	for id := range adapters {
		expected[ProtocolAdapter] = append(expected[ProtocolAdapter], id)
	}
	slices.Sort(expected[ProtocolAdapter])

	classified := 0
	for protocol, ids := range expected {
		for _, id := range ids {
			provider, ok := registry.Get(id)
			if !ok {
				t.Fatalf("missing provider %q", id)
			}
			if provider.Protocol != protocol {
				t.Errorf("%s: protocol = %q, want %q", id, provider.Protocol, protocol)
			}
			if protocol == ProtocolAdapter && provider.Adapter != adapters[id] {
				t.Errorf("%s: adapter = %q, want %q", id, provider.Adapter, adapters[id])
			}
			classified++
		}
	}

	openAIChatCount := 0
	for _, provider := range registry.List() {
		if provider.Protocol == ProtocolOpenAIChat {
			openAIChatCount++
		}
	}
	if openAIChatCount != 71 {
		t.Errorf("openai_chat providers = %d, want 71", openAIChatCount)
	}
	if classified+openAIChatCount != registry.Len() {
		t.Errorf(
			"classified %d + openai_chat %d = %d, want %d",
			classified,
			openAIChatCount,
			classified+openAIChatCount,
			registry.Len(),
		)
	}
}

func TestGoldenProtocolFixtures(t *testing.T) {
	registry, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	tests := []struct {
		id           string
		protocol     Protocol
		baseURL      string
		auth         AuthScheme
		authHeader   string
		supported    []Protocol
		anthropicURL string
	}{
		{
			id:        "openai",
			protocol:  ProtocolOpenAIChat,
			baseURL:   "https://api.openai.com/v1",
			auth:      AuthBearer,
			supported: []Protocol{ProtocolOpenAIChat, ProtocolOpenAIResponses},
		},
		{
			id:         "anthropic",
			protocol:   ProtocolAnthropic,
			baseURL:    "https://api.anthropic.com",
			auth:       AuthHeader,
			authHeader: "x-api-key",
		},
		{
			id:         "google",
			protocol:   ProtocolGemini,
			baseURL:    "https://generativelanguage.googleapis.com",
			auth:       AuthHeader,
			authHeader: "x-goog-api-key",
		},
		{
			id:       "bedrock",
			protocol: ProtocolBedrock,
			auth:     AuthAWSSigV4,
		},
		{
			id:       "ollama",
			protocol: ProtocolOllama,
			auth:     AuthNone,
		},
		{
			id:       "xai",
			protocol: ProtocolOpenAIResponses,
			baseURL:  "https://api.x.ai/v1",
			auth:     AuthBearer,
		},
		{
			id:       "comfyui",
			protocol: ProtocolAdapter,
			baseURL:  "http://localhost:8188",
			auth:     AuthNone,
		},
		{
			id:           "deepseek",
			protocol:     ProtocolOpenAIChat,
			baseURL:      "https://api.deepseek.com/v1",
			auth:         AuthBearer,
			supported:    []Protocol{ProtocolOpenAIChat, ProtocolAnthropic},
			anthropicURL: "https://api.deepseek.com/anthropic",
		},
		{
			id:        "aihubmix",
			protocol:  ProtocolOpenAIChat,
			baseURL:   "https://aihubmix.com/v1",
			auth:      AuthBearer,
			supported: []Protocol{ProtocolOpenAIChat, ProtocolOpenAIResponses, ProtocolAnthropic, ProtocolGemini},
		},
		{
			id:        "opencodezen",
			protocol:  ProtocolOpenAIChat,
			baseURL:   "https://opencode.ai/zen/v1",
			auth:      AuthBearer,
			supported: []Protocol{ProtocolOpenAIChat, ProtocolOpenAIResponses, ProtocolAnthropic, ProtocolGemini},
		},
	}

	for _, tt := range tests {
		provider, ok := registry.Get(tt.id)
		if !ok {
			t.Fatalf("missing provider %q", tt.id)
		}
		if provider.Protocol != tt.protocol {
			t.Errorf("%s: protocol = %q, want %q", tt.id, provider.Protocol, tt.protocol)
		}
		if provider.DefaultBaseURL != tt.baseURL {
			t.Errorf("%s: default_base_url = %q, want %q", tt.id, provider.DefaultBaseURL, tt.baseURL)
		}
		if provider.AuthScheme != tt.auth {
			t.Errorf("%s: auth_scheme = %q, want %q", tt.id, provider.AuthScheme, tt.auth)
		}
		if provider.AuthHeader != tt.authHeader {
			t.Errorf("%s: auth_header = %q, want %q", tt.id, provider.AuthHeader, tt.authHeader)
		}
		if !slices.Equal(provider.SupportedProtocols, tt.supported) {
			t.Errorf("%s: supported_protocols = %v, want %v", tt.id, provider.SupportedProtocols, tt.supported)
		}
		if tt.anthropicURL != "" && provider.ProtocolBaseURLs[ProtocolAnthropic] != tt.anthropicURL {
			t.Errorf(
				"%s: protocol_base_urls[anthropic] = %q, want %q",
				tt.id,
				provider.ProtocolBaseURLs[ProtocolAnthropic],
				tt.anthropicURL,
			)
		}
	}
}
