# Model protocol engines — golden fixture replay

This directory is the Layer 2B protocol engine layer. Six adapters decode
provider wire streams into the normalized sealed event set in `event.go`:

| Engine | Package | Wire format |
| :--- | :--- | :--- |
| OpenAI Chat Completions | `openaichat` | SSE (`text/event-stream`) |
| OpenAI Responses | `openairesponses` | SSE (`text/event-stream`) |
| Anthropic Messages | `anthropic` | SSE (`text/event-stream`) |
| Google Gemini | `gemini` | SSE (`alt=sse`) |
| AWS Bedrock Converse | `bedrock` | binary AWS EventStream (`application/vnd.amazon.eventstream`) |
| Ollama | `ollama` | NDJSON (`/api/chat`, `/api/pull`) |

## Golden replay contract

Each engine owns fixed wire fixtures under `<engine>/testdata/`. The replay
tests read those bytes, feed them through the adapter's `Decode` (and
`FrameReader` / `PullDecoder` where applicable), and compare the full emitted
byte/event sequence with a fixed expected value using `reflect.DeepEqual`
(exact order, exact `Usage` fields, exact `ToolCallDelta` index/id/name/args).
The normal-stream and multi-line boundary fixtures are also replayed through a
`1..7` byte chunked reader to prove parsing does not depend on chunk
boundaries. No test is skipped and no test
uses the network.

Run the suite:

```bash
go test -count=1 ./internal/domain/model/protocol/...
go test -count=1 ./internal/domain/model/...
```

## Fixture provenance

The frozen Node baseline (`/home/hardy/Workspace/LobeHub/lobehub` at
`5270b46b30a`) has no direct wire-byte fixture files for these protocols: its
protocol tests build inline mock streams and assert on the Node stream
transformer. Therefore all wire fixtures below are **handwritten from the
provider wire specification** (OpenAI Chat Completions SSE, OpenAI Responses
SSE, Anthropic Messages SSE, Google GenerateContent SSE, AWS EventStream
binary framing, Ollama NDJSON) and their normalized behavior was cross-checked
against the baseline transformer semantics cited per engine. Expected events
were written from the fixture payload/spec, not generated from the Go
implementation.

### OpenAI Chat Completions (`openaichat`)

Baseline semantics reference:
`packages/model-runtime/src/core/protocols/openaiChatCompletions/stream.ts:175-215`
(usage/tool_calls), `:302-360` (finish_reason + usage + content),
`:440-510` (reasoning_content/reasoning_text/reasoning); tests
`stream.test.ts:10-60` (text/stop) and
`stream.parallelToolCalls.test.ts:37-70` (parallel index-routed calls).

| Fixture | Kind | Provenance | Replay test / coverage |
| :--- | :--- | :--- | :--- |
| `testdata/chat_stream.sse` | SSE normal stream | Spec-handwritten; includes a multi-line `data:` JSON event, reasoning deltas, text deltas, two parallel tool calls, finish reason, usage, `[DONE]` | `TestDecodeStreamAndChunkBoundaries` — full normalized sequence (reasoning/text/tool/done/usage) + byte chunk boundaries + multi-line SSE data |
| `testdata/chat_error.sse` | SSE in-stream error | Spec-handwritten in-stream `{"error":{...}}` | `TestDecodeStreamErrorStopsStream` — exact `protocol.Error` sequence, stops before trailing chunks |
| `testdata/http_error.json` | HTTP 400 error body | Spec-handwritten OpenAI error envelope | `TestDecodeResponseMapsHTTPError` — context-length classification + request ID |
| (inline malformed inputs) | malformed/truncated chunk | Spec/semantics | `TestDecodeMalformedChunksAndNilGuards` — invalid/truncated chunk errors, nil stream/sink guards |

### OpenAI Responses (`openairesponses`)

Baseline semantics reference:
`packages/model-runtime/src/core/protocols/openaiResponses/stream.ts:83-167`
(output item/tool deltas, text/reasoning deltas), `:236-305`
(completed/failed/error/incomplete); tests `stream.test.ts:304-420` and
`stream.tools.test.ts:7-75` (indexed function tool deltas).

| Fixture | Kind | Provenance | Replay test / coverage |
| :--- | :--- | :--- | :--- |
| `testdata/responses_stream.sse` | SSE normal stream | Spec-handwritten; reasoning summary/text deltas, text deltas, two parallel function_call items + argument deltas, `response.completed` usage, `[DONE]` | `TestDecodeStreamAndChunkBoundaries` — full normalized sequence (reasoning/text/tool/usage/done) + byte chunk boundaries |
| `testdata/responses_failed.sse` | SSE failed response | Spec-handwritten `response.failed` with usage + error, followed by a chunk that must not emit | `TestDecodeFailureAndIncompleteStreams` — exact `[Usage, Error]` sequence |
| `testdata/responses_error.sse` | SSE top-level error | Spec-handwritten `{"type":"error",...}` | `TestDecodeFailureAndIncompleteStreams` — exact `[Error]` sequence |
| `testdata/responses_incomplete.sse` | SSE incomplete response | Spec-handwritten `response.incomplete` with `max_output_tokens` | `TestDecodeFailureAndIncompleteStreams` — exact `[Usage, Done(length)]` sequence |
| `testdata/responses_multiline.sse` | SSE multi-line data boundary | Spec-handwritten JSON split across `data:` lines | `TestDecodeStreamMultiLineSSEBoundary` — multi-line SSE + chunk boundaries |
| `testdata/http_error.json` | HTTP 429 error body | Spec-handwritten OpenAI Responses error envelope | `TestDecodeResponseMapsHTTPError` — rate-limit classification + request ID |
| (inline malformed inputs) | malformed/truncated event | Spec/semantics | `TestDecodeMalformedEventsAndNilGuards` — invalid/truncated event errors, nil guards |

### Anthropic Messages (`anthropic`)

Baseline semantics reference:
`packages/model-runtime/src/core/protocols/anthropicMessages/stream.ts:62-70`
(inline error event), `:88-300` (message_start, content blocks, thinking,
input_json_delta, message_delta usage/stop, message_stop); tests
`stream.test.ts:21-119` and `stream.interruption.test.ts:7-130` (truncated
streams and inline errors).

| Fixture | Kind | Provenance | Replay test / coverage |
| :--- | :--- | :--- | :--- |
| `testdata/anthropic_stream.sse` | SSE normal stream | Spec-handwritten; thinking deltas + signature delta ignored, text deltas, two tool_use blocks with interleaved input_json_delta, message_delta usage/stop, message_stop | `TestDecodeStreamAndChunkBoundaries` — full normalized sequence (reasoning/text/tool/usage/done) + byte chunk boundaries |
| `testdata/anthropic_error.sse` | SSE error event | Spec-handwritten `event: error` overloaded_error after message_start, followed by a chunk that must not emit | `TestDecodeStreamErrorStopsStream` — exact `[Error]` sequence; also rate_limit_error mapping |
| `testdata/anthropic_multiline.sse` | SSE multi-line data boundary | Spec-handwritten JSON split across `data:` lines | `TestDecodeMultiLineSSEBoundary` — multi-line SSE + chunk boundaries |
| `testdata/http_error.json` | HTTP 400 error body | Spec-handwritten Anthropic error envelope | `TestDecodeResponseMapsHTTPError` — context-length classification + request ID |
| (inline malformed inputs) | malformed/truncated stream | Spec/semantics | `TestDecodeMalformedInputs` — malformed JSON, missing type/index, unknown block, truncated/empty stream errors |

### Google Gemini (`gemini`)

Baseline semantics reference:
`packages/model-runtime/src/core/streams/google/index.ts:152-260` (prompt
feedback/candidate block reasons, function calls, finish reason, usage),
`packages/model-runtime/src/core/usageConverters/google-ai.ts:12-61`
(prompt/candidate/reasoning/cached token mapping).

| Fixture | Kind | Provenance | Replay test / coverage |
| :--- | :--- | :--- | :--- |
| `testdata/gemini_stream.sse` | SSE normal stream | Spec-handwritten; thought part, text deltas, two functionCall parts (generated IDs), final finishReason STOP + usageMetadata | `TestDecodeStreamAndChunkBoundaries` — full normalized sequence (reasoning/text/tool/usage/done) + byte chunk boundaries |
| `testdata/gemini_blocked.sse` | SSE blocked candidate | Spec-handwritten `finishReason: SAFETY` with usage + content that must not emit | `TestDecodeBlockedAndErrorStreams` — exact `[Usage, Error(content_filter)]` sequence |
| `testdata/gemini_prompt_blocked.sse` | SSE blocked prompt | Spec-handwritten `promptFeedback.blockReason: PROHIBITED_CONTENT` | `TestDecodeBlockedAndErrorStreams` — exact `[Error(content_filter)]` sequence |
| `testdata/gemini_error.sse` | SSE in-stream error | Spec-handwritten `{"error":{code,message,status}}` + trailing chunk | `TestDecodeBlockedAndErrorStreams` — exact `[Error(rate_limit, 429)]` sequence |
| `testdata/gemini_multiline.sse` | SSE multi-line data boundary | Spec-handwritten JSON split across `data:` lines | `TestDecodeMultiLineSSEBoundary` — multi-line SSE + chunk boundaries |
| `testdata/http_error.json` | HTTP 429 error body | Spec-handwritten Google error envelope | `TestDecodeResponseMapsHTTPError` — rate-limit classification + request ID |
| (inline malformed inputs) | malformed/truncated stream | Spec/semantics | `TestDecodeMalformedInputs` — malformed/truncated/empty/truncated-before-finish errors |

### AWS Bedrock Converse (`bedrock`)

Baseline semantics reference:
`packages/model-runtime/src/core/streams/bedrock/claude.ts:30-38` and
`packages/model-runtime/src/core/streams/bedrock/common.ts:8-33` (Bedrock
stream events pass through the Messages event contract and require a terminal
event); the baseline relies on the AWS SDK EventStream decoder, so no raw
binary fixture exists there.

| Fixture | Kind | Provenance | Replay test / coverage |
| :--- | :--- | :--- | :--- |
| `testdata/converse_stream.eventstream` | binary AWS EventStream | Spec-handwritten 15 deterministic CRC-validated frames (`messageStart`, reasoning/text/tool deltas, `contentBlockStart/Stop`, `messageStop`, `metadata` usage) per AWS EventStream binary framing + Bedrock ConverseStream schema | `TestEventStreamFrameDecoding`, `TestDecodeConverseStreamAndChunkBoundaries` — frame decode, full normalized sequence (reasoning/text/tool/done/usage) + byte chunk boundaries; `DecodeResponse` success path |
| `testdata/converse_error.eventstream` | binary AWS EventStream exception | Spec-handwritten exception frame (`throttlingException`) followed by a frame that must not emit | `TestDecodeConverseStreamErrorStopsStream` — exact `[Error(rate_limit)]` sequence |
| `testdata/http_error.json` | HTTP 403 error body | Spec-handwritten Bedrock error envelope | `TestDecodeResponseMapsHTTPErrorAndDecodesSuccess` — permission classification |
| (inline frames/inputs) | corrupt/truncated frames | Spec/semantics | `TestEventStreamFrameErrors`, `TestDecodeConverseErrorFrame`, `TestDecodeCorruptStreamReturnsError` — prelude/message CRC, truncation, oversized/invalid frames, error frames |

### Ollama (`ollama`)

Baseline semantics reference:
`packages/model-runtime/src/core/streams/ollama.ts:10-49` (thinking,
tool_calls, done/content mapping); `ollama.test.ts:160-262` (tool calls +
usage fields); `packages/model-runtime/src/providers/ollama/index.ts:135-163`
(prompt_eval_count/eval_count and done_reason); pull progress stream
`packages/model-runtime/src/core/streams/model.ts:32-60`.

| Fixture | Kind | Provenance | Replay test / coverage |
| :--- | :--- | :--- | :--- |
| `testdata/chat_stream.ndjson` | NDJSON normal stream | Spec-handwritten; thinking deltas, text deltas, tool_calls line, final done chunk with `done_reason` + `prompt_eval_count`/`eval_count`; final line intentionally unterminated | `TestDecodeChatStreamAndChunkBoundaries` — full normalized sequence (reasoning/text/tool/done/usage) + byte chunk boundaries + unterminated final line |
| `testdata/chat_error.ndjson` | NDJSON error line | Spec-handwritten `{"error":"..."}` followed by a line that must not emit | `TestDecodeChatStreamErrorStopsStream` — exact `[Error(stream)]` sequence; structured error object covered by `TestDecodeChatStreamObjectError` |
| `testdata/pull_stream.ndjson` | NDJSON pull progress | Spec-handwritten `/api/pull` status lines | `TestPullDecoderStreamAndChunkBoundaries`, `TestDecodePullResponse` — full progress sequence + chunk boundaries |
| `testdata/pull_error.ndjson` | NDJSON pull error | Spec-handwritten `/api/pull` error line | `TestPullDecoderErrorStopsStream` — progress + error sequence |
| `testdata/http_error.json` | HTTP 404 error body | Spec-handwritten Ollama error envelope | `TestDecodeChatResponseMapsHTTPError` — not_found classification + request ID |
| (inline malformed inputs) | corrupt NDJSON / done reason | Spec/semantics | `TestDecodeChatStreamCorruptInput`, `TestDecodeChatDoneReasonLength`, `TestPullDecoderCorruptInput` |

## Coverage summary

| Engine | Normal: text | Normal: reasoning | Normal: tool delta | Usage exact | Done | Error / blocked | Boundary |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: | :---: |
| `openaichat` | yes | yes | yes | yes | yes | in-stream error + malformed | multi-line SSE + 1..7 byte chunks |
| `openairesponses` | yes | yes | yes | yes | yes | failed/error/incomplete + malformed | multi-line SSE + 1..7 byte chunks |
| `anthropic` | yes | yes | yes | yes | yes | error event + malformed/truncated | multi-line SSE + 1..7 byte chunks |
| `gemini` | yes | yes | yes | yes | yes | blocked/prompt-blocked/error + malformed/truncated | multi-line SSE + 1..7 byte chunks |
| `bedrock` | yes | yes | yes | yes | yes | exception/error frame + corrupt/truncated frames | EventStream binary frame split at 1..7 byte chunks |
| `ollama` | yes | yes | yes | yes | yes | NDJSON error + corrupt input | NDJSON 1..7 byte chunks + unterminated last line |

At Layer 2B exit, the replay suite exposed no contradiction between the Go
decoders and the frozen baseline/protocol semantics, so no protocol engine
source code required modification.
