// Package providers loads the declarative model-provider manifest set embedded
// in the lobe-core binary.
//
// The package is intentionally data-only. It parses and validates TOML
// manifests, exposes lookup by provider ID and a sorted list, and performs no
// HTTP calls, protocol encoding, credential lookup, or secret decryption.
// Those responsibilities belong to the protocol engines and the RouterRuntime
// middleware chain built on top of this registry.
//
// # Baseline
//
// The manifests are transcribed from the frozen LobeHub baseline at commit
// 5270b46b30a (v2.3.9):
//
//   - packages/model-runtime/src/providers/<dir>/index.ts carries the actual
//     base URL, runtime factory, authentication, headers, and model-specific
//     handling for each provider.
//   - packages/model-bank/src/modelProviders/<file>.ts carries the provider ID
//     and display name.
//   - packages/model-bank/src/aiModels/** (exported as LOBE_DEFAULT_MODEL_LIST)
//     carries the default model catalog used to derive the capability matrix.
//   - core/openaiCompatible, core/anthropicCompatible, and
//     core/RouterRuntime carry shared defaults such as OpenAI Bearer auth and
//     the Anthropic base URL.
//
// Resolution LOBE-608 fixes the provider count at 92. The baseline directory
// packages/model-runtime/src/providers/ contains 93 directories because utils/
// is shared helper code, not a vendor. Each manifest filename is the canonical
// ModelProvider ID (for example azure.toml for the azureOpenai/ directory and
// githubcopilot.toml for githubCopilot/).
//
// # Schema
//
// | Field                 | Type                | Required | Meaning |
// | --------------------- | ------------------- | -------- | ------- |
// | id                    | string              | yes      | Canonical ModelProvider ID; must match the TOML filename stem. |
// | name                  | string              | yes      | Display name from model-bank metadata. |
// | protocol              | string              | yes      | Primary protocol engine, or "adapter". |
// | supported_protocols   | array<string>       | no       | Every protocol engine the provider can route to; includes the primary protocol when present. |
// | adapter               | string              | conditional | Required when protocol = "adapter"; forbidden otherwise. |
// | default_base_url      | string              | no       | Default base URL resolved for the primary protocol. Omitted when the baseline has no static URL. |
// | protocol_base_urls    | table<string,string>| no       | Alternate base URL per supported protocol. |
// | auth_scheme           | string              | yes      | How credentials are attached to outbound requests. |
// | auth_header           | string              | conditional | Header name for auth_scheme = "header". |
// | auth_prefix           | string              | no       | Value prefix for auth_scheme = "header" (for example "Key "). |
// | extra_headers         | table<string,string>| no       | Static headers sent on provider requests. |
// | model_overrides       | table<string,table> | no       | Per-exact-model overrides; see ModelOverride. |
// | error_mapping         | array<table>        | no       | Explicit upstream-failure selectors and normalized error types. |
// | capabilities          | table<string,bool>  | yes      | Provider-level capability matrix; see Capabilities. |
//
// # Protocols
//
// Allowed protocol values are the six protocol engines plus the adapter marker:
//
//   - openai_chat: OpenAI Chat Completions (SSE, tool calls, reasoning).
//   - openai_responses: OpenAI Responses API.
//   - anthropic: Anthropic Messages.
//   - gemini: Google GenAI Gemini.
//   - bedrock: AWS Bedrock EventStream.
//   - ollama: Ollama NDJSON.
//   - adapter: reserved for providers whose wire contract needs a dedicated Go
//     adapter (image/video/music/speech generation endpoints, specialized
//     auth/routing, or a host-injected router).
//
// Providers that implement multiple protocols (for example deepseek with
// openai_chat + anthropic, or aihubmix with openai_chat + openai_responses +
// anthropic + gemini) set protocol to the primary/default protocol and list
// every engine in supported_protocols. For those providers auth_scheme and
// default_base_url describe the primary protocol; secondary protocols use the
// auth scheme and base URL of their own protocol engine unless
// protocol_base_urls overrides the URL.
//
// # Authentication
//
// Allowed auth_scheme values:
//
//   - bearer: "Authorization: Bearer <key>".
//   - header: "<auth_header>: <auth_prefix><key>"; auth_prefix is optional.
//   - aws_sigv4: AWS SigV4 signing (Bedrock).
//   - google_vertex: Google Vertex AI application default credentials.
//   - github_token: GitHub token exchange to a GitHub Copilot bearer token.
//   - none: no credentials (local Ollama/ComfyUI, or a host-configured router).
//
// Secrets are never stored in manifests.
//
// A few baseline providers support more than one authentication mode. The
// manifest records the primary mode: Bedrock accepts an API key over HTTP
// bearer auth in addition to SigV4; Azure OpenAI uses Bearer auth against its
// /openai/v1 chat surface while its transcription client uses the api-key
// header; Doubao Speech uses X-Api-Key or the legacy X-Api-Access-Key +
// X-Api-App-Id pair; ComfyUI defaults to no auth and can be configured for
// basic, bearer, or custom headers; LobeHub's hosted channels supply their own
// credentials.
//
// # Capabilities
//
// Capability flags are derived from the frozen baseline rather than invented:
//
//   - chat and streaming: the provider has chat model cards or a concrete chat
//     runtime. streaming is false when the runtime forces non-streaming calls
//     (straico) or when chat is unavailable. streaming requires chat.
//   - tools, structured_output, reasoning, vision, audio_input, video_input,
//     image_output, and search: at least one default model card declares the
//     corresponding ability (functionCall, structuredOutput, reasoning, vision,
//     audio, video, imageOutput, search).
//   - embeddings, image_generation, video_generation, music_generation, tts,
//     stt, realtime, and decisions: a default model card has the corresponding
//     model type (embedding, image, video, text2music, tts, asr, realtime,
//     decision), or the provider runtime explicitly implements the method
//     (embeddings, createImage, createVideo, createMusic, textToSpeech,
//     transcribe, decide).
//
// Four providers have no static default model cards in model-bank: lobehub,
// magpie, newapi, and straico. Their flags come from the runtime code paths
// that build their model list (for example magpie maps model kinds and
// abilities from its gateway, and straico forces stream=false and maps
// reasoning/vision from its metadata). Dynamic catalog contents remain a
// runtime concern.
//
// # Validation
//
// Loading is strict:
//
//   - TOML syntax and type errors are rejected with filename, line, and key
//     when the parser reports them.
//   - Unknown TOML fields are rejected using the decoder's Undecoded key list;
//     there is no permissive mode.
//   - id is required, lowercase, and must equal the filename stem.
//   - Provider IDs must be unique across the loaded filesystem.
//   - name is required and must not contain control characters.
//   - protocol must be one of the six engines or adapter; adapter requires an
//     adapter identifier and non-adapter manifests must leave adapter empty.
//   - supported_protocols must contain valid, unique engine protocols and must
//     include the primary protocol for non-adapter providers.
//   - Base URLs must be absolute http/https URLs with a host, no userinfo, and
//     no query or fragment.
//   - auth_scheme must be valid; header auth requires a valid header name and
//     forbids control characters; other schemes forbid auth_header/auth_prefix.
//   - Header names must be RFC 7230 tokens and header values must not contain
//     control characters.
//   - model_overrides keys must be exact, non-empty model IDs; each override
//     must set at least one field and its base_url, api_mode, drop_params, and
//     extra_headers are validated.
//   - Each error_mapping rule must set at least one selector, a valid HTTP
//     status when present, and a valid normalized error_type.
//   - capabilities must enable at least one flag and streaming requires chat.
//
// # Uncovered baseline behavior
//
// The manifests deliberately do not encode imperative JavaScript payload
// rewrites (handlePayload), provider-specific retry/token caching, dynamic
// per-request headers (for example Higress x-Request-Id, ChatGPT session-id
// and version, OpenCode x-opencode-session), model-prefix routing tables in
// RouterRuntime, or dynamic model catalogs fetched at runtime. Several
// providers have no static base URL in the baseline and omit default_base_url:
// azure, azureai, bedrock, fal, higress, lobehub, newapi, ollama, and vertexai.
// These gaps are listed in the L2B-4 delivery report so later RouterRuntime
// work can address them explicitly.
package providers
