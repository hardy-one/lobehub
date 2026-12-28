import type { Debugger } from 'debug';
import type OpenAI from 'openai';

import { toWireReasoningEffort } from '../../../providers/hunyuan/modelId';
import type {
  ChatCompletionTool,
  GenerateObjectOptions,
  GenerateObjectPayload,
  GenerateObjectSchema,
} from '../../../types';
import type { OpenAICompatibleRuntimeContext } from '../../openaiCompatible/context';
import type {
  ChatCompletionCreateParamsWithPromptCacheKey,
  OpenAICompatibleFactoryOptions,
} from '../../openaiCompatible/factoryOptions';
import {
  isStrictSchemaCompatible,
  validateJsonSchema,
} from '../../openaiCompatible/jsonSchemaValidation';
import {
  parseStructuredOutputText,
  parseStructuredToolArguments,
  StructuredOutputError,
  validateJsonSchemaValue,
} from '../../openaiCompatible/structuredOutput';
import type { ChatPayloadForTransformStream } from '../../streams/protocol';
import { convertOpenAIUsage } from '../../usageConverters/openai';
import { convertOpenAIMessages } from './messages';

type Runtime = OpenAICompatibleRuntimeContext;
type Factory = OpenAICompatibleFactoryOptions;

type GenerateObjectReasoningParams = Pick<GenerateObjectPayload, 'reasoning_effort' | 'thinking'>;
/** `requestModel` is the id the upstream receives. */
export const getGenerateObjectReasoningParams = (
  { reasoning_effort, thinking }: GenerateObjectReasoningParams,
  requestModel: string,
) =>
  reasoning_effort && thinking?.type !== 'disabled'
    ? { reasoning_effort: toWireReasoningEffort(requestModel, reasoning_effort) }
    : {};

/**
 * Detect provider 400/422 errors that reject `response_format: { type: 'json_schema' }`.
 * Known message variants from the DeepSeek family (official API and gateways proxying it):
 * - `This response_format type is unavailable now`
 * - `response_format.type \`json_schema\` is unavailable now`
 */
export const isResponseFormatUnsupportedError = (error: unknown): boolean => {
  const err = error as { error?: { message?: unknown }; message?: unknown };
  const message = [err?.message, err?.error?.message]
    .filter((value): value is string => typeof value === 'string')
    .join('\n');
  if (!message) return false;

  return /(?:response_format|json_schema)[^]*?(?:unavailable|not +support)/i.test(message);
};

const convertGenerateObjectMessages = async (
  runtime: Runtime,
  factory: Factory,
  { messages, model }: GenerateObjectPayload,
) => {
  return convertOpenAIMessages(messages as any, {
    forceImageBase64: factory.chatCompletion?.forceImageBase64,
    forceVideoBase64: factory.chatCompletion?.forceVideoBase64,
    model,
    thoughtSignatureScope: await runtime.getSignatureScope(
      runtime.getMappedModelId(model),
      'thought_signature',
      'chat_completions',
    ),
  });
};

const handleGenerateObjectPayload = (
  runtime: Runtime,
  factory: Factory,
  payload: GenerateObjectPayload,
  requestPayload: ChatCompletionCreateParamsWithPromptCacheKey,
) => {
  return factory.generateObject?.handlePayload
    ? factory.generateObject.handlePayload(payload, requestPayload, runtime._options)
    : requestPayload;
};

/**
 * Simulate schema-based structured output through a forced tool call, for
 * providers that do not support `response_format: { type: 'json_schema' }`.
 * Returns the parsed schema object — the same shape as the json_schema path.
 */
export const generateObjectViaToolCalling = async (
  runtime: Runtime,
  factory: Factory,
  payload: GenerateObjectPayload,
  options: GenerateObjectOptions | undefined,
  usagePayload: ChatPayloadForTransformStream,
) => {
  const { schema, model } = payload;

  // Apply schema transformation if configured
  const processedSchema = factory.generateObject?.handleSchema
    ? { ...schema!, schema: factory.generateObject.handleSchema(schema!.schema) }
    : schema!;

  // Only forward `strict` when the schema actually fits the strict tool-schema subset.
  // DeepSeek `/beta` and other strict validators reject optional properties, missing
  // `additionalProperties: false`, and constraints such as `minLength` with a 400.
  const strict =
    processedSchema.strict === true && isStrictSchemaCompatible(processedSchema.schema);

  const tool: ChatCompletionTool = {
    function: {
      description:
        processedSchema.description ||
        'Generate structured output according to the provided schema',
      name: processedSchema.name || 'structured_output',
      parameters: processedSchema.schema,
      ...(strict ? { strict: true } : {}),
    },
    type: 'function',
  };

  const res = await runtime.client.chat.completions.create(
    runtime.withMappedRequestModel(
      handleGenerateObjectPayload(runtime, factory, payload, {
        ...getGenerateObjectReasoningParams(payload, runtime.getMappedModelId(payload.model)),
        messages: await convertGenerateObjectMessages(runtime, factory, payload),
        model,
        ...runtime.resolvePromptCacheKeyParams(model, options?.user),
        tool_choice: { function: { name: tool.function.name }, type: 'function' },
        tools: [tool],
        user: options?.user,
      }),
      payload.model,
    ) as OpenAI.ChatCompletionCreateParamsNonStreaming,
    { headers: options?.headers, signal: options?.signal },
  );

  if (res.usage) {
    await options?.onUsage?.(convertOpenAIUsage(res.usage, usagePayload));
  }

  // Structural type keeps this compatible across openai SDK majors (v6
  // widened tool_calls to a function/custom union).
  const toolCalls = res.choices?.[0]?.message?.tool_calls as
    { function?: { arguments: string; name: string } }[] | undefined;
  const toolCall =
    toolCalls?.find((item) => item.function?.name === tool.function.name) ?? toolCalls?.[0];

  const finishReason = res.choices?.[0]?.finish_reason;
  const content = res.choices?.[0]?.message?.content;

  if (!toolCall?.function) {
    let fallbackReason: string | undefined;

    if (typeof content === 'string' && content.trim()) {
      try {
        const parsed = parseStructuredOutputText(content);
        if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
          const validation = validateJsonSchema(parsed, processedSchema.schema);
          if (validation.valid) {
            return parseStructuredToolArguments(parsed, {
              finishReason,
              truncated: finishReason === 'length',
            });
          }
          fallbackReason = validation.reason;
        } else {
          fallbackReason = 'parsed content is not a JSON object';
        }
      } catch (error) {
        fallbackReason =
          error instanceof StructuredOutputError ? error.reason : 'invalid JSON content';
      }
    }

    throw new StructuredOutputError('no tool calls returned', {
      finishReason,
      hasTextContent: !!content,
      model,
      provider: runtime.id,
      responseId: res.id,
      ...(fallbackReason ? { fallbackReason } : {}),
    });
  }

  return parseStructuredToolArguments(toolCall.function.arguments, {
    finishReason,
    truncated: finishReason === 'length',
  });
};

/** Structured output through `response_format: { type: 'json_schema' }`. */
export const generateObjectViaJsonSchema = async (
  runtime: Runtime,
  factory: Factory,
  payload: GenerateObjectPayload,
  processedSchema: GenerateObjectSchema,
  options: GenerateObjectOptions | undefined,
  usagePayload: ChatPayloadForTransformStream,
  log: Debugger,
) => {
  const { model } = payload;

  log('calling chat.completions.create for structured output');
  // Routing policy (including the tool-calling fallback when the upstream
  // rejects `json_schema`) belongs to the dispatcher, not here: this
  // function makes a single request and lets provider errors surface.
  const res = await runtime.client.chat.completions.create(
    runtime.withMappedRequestModel(
      handleGenerateObjectPayload(runtime, factory, payload, {
        ...getGenerateObjectReasoningParams(payload, runtime.getMappedModelId(payload.model)),
        messages: await convertGenerateObjectMessages(runtime, factory, payload),
        model,
        response_format: { json_schema: processedSchema, type: 'json_schema' },
        ...runtime.resolvePromptCacheKeyParams(model, options?.user),
        user: options?.user,
      }),
      model,
    ) as OpenAI.ChatCompletionCreateParamsNonStreaming,
    { headers: options?.headers, signal: options?.signal },
  );
  if (res.usage) {
    await options?.onUsage?.(convertOpenAIUsage(res.usage, usagePayload));
  }

  const text = res.choices?.[0]?.message?.content;

  log('received structured output from Chat Completions API, length: %d', text?.length || 0);

  return parseStructuredOutputText(text);
};

/** Force the model to call one of `payload.tools` and return the parsed calls. */
export const generateToolCallsViaChatCompletions = async (
  runtime: Runtime,
  factory: Factory,
  payload: GenerateObjectPayload,
  options: GenerateObjectOptions | undefined,
  usagePayload: ChatPayloadForTransformStream | undefined,
  log: Debugger,
) => {
  const { model, tools } = payload;

  log('calling chat.completions.create for tool calling');
  const msgs = await convertGenerateObjectMessages(runtime, factory, payload);

  const res = await runtime.client.chat.completions.create(
    runtime.withMappedRequestModel(
      handleGenerateObjectPayload(runtime, factory, payload, {
        ...getGenerateObjectReasoningParams(payload, runtime.getMappedModelId(payload.model)),
        messages: msgs,
        model,
        ...runtime.resolvePromptCacheKeyParams(model, options?.user),
        tool_choice: 'required',
        tools,
        user: options?.user,
      }),
      payload.model,
    ) as OpenAI.ChatCompletionCreateParamsNonStreaming,
    { headers: options?.headers, signal: options?.signal },
  );

  if (res.usage) {
    await options?.onUsage?.(convertOpenAIUsage(res.usage, usagePayload));
  }

  const toolCalls = res.choices?.[0]?.message?.tool_calls;
  const finishReason = res.choices?.[0]?.finish_reason;
  if (!toolCalls?.length) {
    const content = res.choices?.[0]?.message?.content;
    if (content) {
      try {
        const parsed = parseStructuredToolArguments(content, {
          finishReason,
          truncated: finishReason === 'length',
        });
        // Only synthesize a tool call when the request asked for exactly one tool and the parsed
        // content satisfies that tool's parameter schema. With several tools there is no honest
        // name to attach, and content that fails the schema must not be reported as a real call.
        if (tools?.length === 1) {
          const parameters = tools[0]?.function?.parameters;
          const validation = validateJsonSchemaValue(parsed, parameters);
          if (validation.valid) {
            return [
              {
                arguments: parsed,
                name: tools[0]?.function?.name ?? 'structured_output',
              },
            ];
          }
        }
      } catch {
        // Fall through to the original structured-output error.
      }
    }
    throw new StructuredOutputError('no tool calls returned', {
      finishReason,
      hasTextContent: !!content,
      model,
      provider: runtime.id,
      responseId: res.id,
    });
  }

  return toolCalls.map((item) => {
    if (!('function' in item) || !item.function) {
      throw new StructuredOutputError('function tool call required');
    }
    return {
      arguments: parseStructuredToolArguments(item.function.arguments, {
        finishReason,
        truncated: finishReason === 'length',
      }),
      name: item.function.name,
    };
  });
};
