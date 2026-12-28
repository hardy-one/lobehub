// @vitest-environment node
import { AgentRuntimeErrorType } from '@lobechat/types';
import OpenAI from 'openai';
import type { Mock } from 'vitest';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { createOpenAICompatibleRuntime, isResponseFormatUnsupportedError } from './index';

// Pricing lookup reaches into model-bank's async provider loading, which is
// irrelevant to these tests (and unavailable in some monorepo test setups).
vi.mock('../../utils/getModelPricing', () => ({
  getModelPricing: vi.fn().mockResolvedValue(undefined),
}));

const TestRuntime = createOpenAICompatibleRuntime({
  baseURL: 'https://api.test.com/v1',
  provider: 'testprovider',
});

const generateObjectPayload = {
  messages: [{ content: 'Generate a handoff', role: 'user' as const }],
  model: 'gpt-anything',
  schema: {
    name: 'task_topic_handoff',
    schema: {
      additionalProperties: false,
      properties: { summary: { type: 'string' }, title: { type: 'string' } },
      required: ['title', 'summary'],
      type: 'object' as const,
    },
  },
};

const toolCallResponse = {
  choices: [
    {
      message: {
        tool_calls: [
          {
            function: {
              arguments: '{"summary":"Task completed","title":"Done"}',
              name: 'task_topic_handoff',
            },
            id: 'call_1',
            type: 'function',
          },
        ],
      },
    },
  ],
};

const responseFormatUnsupportedError = Object.assign(
  new Error('400 Error from provider (DeepSeek): This response_format type is unavailable now'),
  { status: 400 },
);

const providerContentFilterError = new OpenAI.BadRequestError(
  400,
  {
    code: 'content_filter',
    message: 'The provider blocked this prompt.',
    type: 'content_filter',
  },
  'content filter',
  new Headers(),
);

describe('isResponseFormatUnsupportedError', () => {
  it('should match DeepSeek json_schema rejection variants', () => {
    expect(
      isResponseFormatUnsupportedError(new Error('This response_format type is unavailable now')),
    ).toBe(true);
    expect(
      isResponseFormatUnsupportedError({
        error: {
          message:
            'Failed to deserialize the JSON body into the target type: response_format: response_format.type `json_schema` is unavailable now at line 1 column 1193',
        },
      }),
    ).toBe(true);
  });

  it('should not match unrelated errors', () => {
    expect(isResponseFormatUnsupportedError(new Error('Insufficient Balance'))).toBe(false);
    expect(isResponseFormatUnsupportedError(undefined)).toBe(false);
    expect(isResponseFormatUnsupportedError('response_format')).toBe(false);
  });
});

describe('generateObject tool-calling fallback plain-text recovery', () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  const createInstance = () => new TestRuntime({ apiKey: 'test' });
  const getCreateMock = (instance: any) => instance.client.chat.completions.create as Mock;
  const deepseekPayload = { ...generateObjectPayload, model: 'deepseek-v4-flash' };

  const contentResponse = (content: string, extra: Record<string, unknown> = {}) => ({
    id: 'resp_text',
    choices: [{ finish_reason: 'stop', message: { content } }],
    ...extra,
  });

  it('should accept plain-text JSON content that satisfies the schema', async () => {
    const instance = createInstance();
    vi.spyOn((instance as any).client.chat.completions, 'create').mockResolvedValue(
      contentResponse('{"summary":"Task completed","title":"Done"}') as any,
    );

    const result = await instance.generateObject(deepseekPayload);

    expect(result).toEqual({ summary: 'Task completed', title: 'Done' });
    expect(getCreateMock(instance)).toHaveBeenCalledTimes(1);
  });

  it('should accept fenced JSON content within parseStructuredOutputText tolerance', async () => {
    const instance = createInstance();
    vi.spyOn((instance as any).client.chat.completions, 'create').mockResolvedValue(
      contentResponse('```json\n{"summary":"Task completed","title":"Done"}\n```') as any,
    );

    await expect(instance.generateObject(deepseekPayload)).resolves.toEqual({
      summary: 'Task completed',
      title: 'Done',
    });
  });

  it.each([
    ['missing required field', '{"title":"Done"}'],
    ['extra field with additionalProperties: false', '{"extra":"x","summary":"s","title":"t"}'],
    ['wrong field type', '{"summary":42,"title":"Done"}'],
    ['root array instead of object', '[{"summary":"s","title":"t"}]'],
  ])('should reject content that violates the schema (%s)', async (_label, content) => {
    const instance = createInstance();
    vi.spyOn((instance as any).client.chat.completions, 'create').mockResolvedValue(
      contentResponse(content) as any,
    );

    let caught: any;
    try {
      await instance.generateObject(deepseekPayload);
    } catch (error) {
      caught = error;
    }

    expect(caught).toMatchObject({
      context: {
        fallbackReason: expect.any(String),
        finishReason: 'stop',
        hasTextContent: true,
        model: 'deepseek-v4-flash',
        provider: 'testprovider',
        responseId: 'resp_text',
      },
      name: 'StructuredOutputError',
      reason: 'no tool calls returned',
    });
    expect(getCreateMock(instance)).toHaveBeenCalledTimes(1);
  });

  it('should pass strict to the tool definition only when requested', async () => {
    const instance = createInstance();
    vi.spyOn((instance as any).client.chat.completions, 'create').mockResolvedValue(
      toolCallResponse as any,
    );

    await instance.generateObject({
      ...deepseekPayload,
      schema: { ...deepseekPayload.schema, strict: true },
    });

    const requestPayload = getCreateMock(instance).mock.calls[0][0];
    expect(requestPayload.tools[0].function.strict).toBe(true);
  });

  it.each([
    [
      'optional property',
      {
        additionalProperties: false,
        properties: { summary: { type: 'string' }, title: { type: 'string' } },
        required: ['title'],
        type: 'object' as const,
      },
    ],
    [
      'unsupported minLength constraint',
      {
        additionalProperties: false,
        properties: { title: { minLength: 1, type: 'string' } },
        required: ['title'],
        type: 'object' as const,
      },
    ],
    [
      'missing additionalProperties: false',
      {
        properties: { title: { type: 'string' } },
        required: ['title'],
        type: 'object' as const,
      },
    ],
  ])('should omit strict when the schema is not strict-compatible (%s)', async (_label, schema) => {
    const instance = createInstance();
    vi.spyOn((instance as any).client.chat.completions, 'create').mockResolvedValue(
      toolCallResponse as any,
    );

    await instance.generateObject({
      ...deepseekPayload,
      schema: { name: 'task_topic_handoff', schema, strict: true },
    });

    const requestPayload = getCreateMock(instance).mock.calls[0][0];
    expect(requestPayload.tools[0].function).not.toHaveProperty('strict');
  });

  it('should omit strict from the tool definition when the schema does not set it', async () => {
    const instance = createInstance();
    vi.spyOn((instance as any).client.chat.completions, 'create').mockResolvedValue(
      toolCallResponse as any,
    );

    await instance.generateObject(deepseekPayload);

    const requestPayload = getCreateMock(instance).mock.calls[0][0];
    expect(requestPayload.tools[0].function).not.toHaveProperty('strict');
  });

  it('should keep the tool_call path unchanged even when content is invalid JSON', async () => {
    const instance = createInstance();
    vi.spyOn((instance as any).client.chat.completions, 'create').mockResolvedValue({
      choices: [
        {
          finish_reason: 'tool_calls',
          message: {
            content: 'not json at all',
            tool_calls: toolCallResponse.choices[0].message.tool_calls,
          },
        },
      ],
    } as any);

    await expect(instance.generateObject(deepseekPayload)).resolves.toEqual({
      summary: 'Task completed',
      title: 'Done',
    });
  });
});

describe('generateObject tool-calling fallback', () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  const createInstance = () => new TestRuntime({ apiKey: 'test' });

  const getCreateMock = (instance: any) => instance.client.chat.completions.create as Mock;

  it('should proactively use tool calling for DeepSeek-family models', async () => {
    const instance = createInstance();
    vi.spyOn((instance as any).client.chat.completions, 'create').mockResolvedValue(
      toolCallResponse as any,
    );

    const result = await instance.generateObject({
      ...generateObjectPayload,
      model: 'deepseek-v4-flash',
    });

    const createMock = getCreateMock(instance);
    expect(createMock).toHaveBeenCalledTimes(1);

    const requestPayload = createMock.mock.calls[0][0];
    expect(requestPayload.response_format).toBeUndefined();
    expect(requestPayload.tool_choice).toEqual({
      function: { name: 'task_topic_handoff' },
      type: 'function',
    });
    expect(result).toEqual({ summary: 'Task completed', title: 'Done' });
  });

  it('should retry via tool calling when the provider rejects json_schema', async () => {
    const instance = createInstance();
    vi.spyOn((instance as any).client.chat.completions, 'create')
      .mockRejectedValueOnce(responseFormatUnsupportedError)
      .mockResolvedValueOnce(toolCallResponse as any);

    // model id gives no hint that the upstream is DeepSeek (e.g. gateway alias)
    const result = await instance.generateObject({ ...generateObjectPayload, model: 'big-pickle' });

    const createMock = getCreateMock(instance);
    expect(createMock).toHaveBeenCalledTimes(2);

    const firstPayload = createMock.mock.calls[0][0];
    expect(firstPayload.response_format).toEqual(expect.objectContaining({ type: 'json_schema' }));

    const retryPayload = createMock.mock.calls[1][0];
    expect(retryPayload.response_format).toBeUndefined();
    expect(retryPayload.tool_choice).toEqual({
      function: { name: 'task_topic_handoff' },
      type: 'function',
    });
    expect(result).toEqual({ summary: 'Task completed', title: 'Done' });
  });

  it('should fail immediately on soft tool-call failures after the json_schema fallback', async () => {
    const instance = createInstance();
    const textOnly = {
      choices: [{ finish_reason: 'stop', message: { content: 'A plain-text answer.' } }],
    };
    const createMock = vi
      .spyOn((instance as any).client.chat.completions, 'create')
      .mockRejectedValueOnce(responseFormatUnsupportedError)
      .mockResolvedValue(textOnly as any);

    await expect(
      instance.generateObject({ ...generateObjectPayload, model: 'big-pickle' }),
    ).rejects.toMatchObject({
      context: {
        finishReason: 'stop',
        hasTextContent: true,
        model: 'big-pickle',
        provider: 'testprovider',
      },
      reason: 'no tool calls returned',
    });

    expect(createMock).toHaveBeenCalledTimes(2);
    const fallbackPayload = createMock.mock.calls[1][0] as any;
    expect(fallbackPayload.messages).toEqual(generateObjectPayload.messages);
  });

  it('should not retry on unrelated provider errors', async () => {
    const instance = createInstance();
    vi.spyOn((instance as any).client.chat.completions, 'create').mockRejectedValue(
      Object.assign(new Error('Insufficient Balance'), { status: 402 }),
    );

    await expect(
      instance.generateObject({ ...generateObjectPayload, model: 'big-pickle' }),
    ).rejects.toMatchObject({ message: expect.stringContaining('Insufficient Balance') });

    expect(getCreateMock(instance)).toHaveBeenCalledTimes(1);
  });

  it('should classify content_filter error codes as provider content policy violations', async () => {
    const instance = createInstance();
    vi.spyOn((instance as any).client.chat.completions, 'create').mockRejectedValue(
      providerContentFilterError,
    );

    await expect(
      instance.generateObject({
        ...generateObjectPayload,
        model: 'gpt-4o',
        responseApi: false,
      }),
    ).rejects.toMatchObject({
      error: {
        code: 'content_filter',
        type: 'content_filter',
      },
      errorType: AgentRuntimeErrorType.ProviderContentPolicyViolation,
    });

    expect(getCreateMock(instance)).toHaveBeenCalledTimes(1);
  });

  it('should classify nested content_filter payloads as provider content policy violations', async () => {
    const instance = createInstance();
    vi.spyOn((instance as any).client.chat.completions, 'create').mockRejectedValue(
      new OpenAI.APIError(
        400,
        {
          error: {
            code: 'content_filter',
            message: 'The provider blocked this prompt.',
            type: 'content_filter',
          },
          status: 400,
        },
        'content filter',
        new Headers(),
      ),
    );

    await expect(
      instance.generateObject({
        ...generateObjectPayload,
        model: 'gpt-4o',
        responseApi: false,
      }),
    ).rejects.toMatchObject({
      error: {
        error: expect.objectContaining({
          code: 'content_filter',
          type: 'content_filter',
        }),
      },
      errorType: AgentRuntimeErrorType.ProviderContentPolicyViolation,
    });

    expect(getCreateMock(instance)).toHaveBeenCalledTimes(1);
  });

  it('should classify content policy finish reasons as provider content policy violations', async () => {
    const instance = createInstance();
    vi.spyOn((instance as any).client.chat.completions, 'create').mockRejectedValue(
      new OpenAI.APIError(
        400,
        {
          choices: [{ finish_reason: 'content_policy_violation' }],
          message: 'The provider blocked this prompt.',
          status: 400,
        },
        'content filter',
        new Headers(),
      ),
    );

    await expect(
      instance.generateObject({
        ...generateObjectPayload,
        model: 'gpt-4o',
        responseApi: false,
      }),
    ).rejects.toMatchObject({
      error: {
        choices: [expect.objectContaining({ finish_reason: 'content_policy_violation' })],
      },
      errorType: AgentRuntimeErrorType.ProviderContentPolicyViolation,
    });

    expect(getCreateMock(instance)).toHaveBeenCalledTimes(1);
  });
});

describe('generateObject via Responses API', () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  const createInstance = () => new TestRuntime({ apiKey: 'test' });

  const multimodalPayload = {
    ...generateObjectPayload,
    messages: [
      { content: 'You distil standards.', role: 'system' as const },
      {
        content: [
          { text: 'What is wrong in this frame?', type: 'text' as const },
          {
            image_url: { detail: 'high' as const, url: 'data:image/png;base64,AAAA' },
            type: 'image_url' as const,
          },
        ],
        role: 'user' as const,
      },
    ],
    responseApi: true,
  };

  it('should convert content parts to Responses input parts', async () => {
    const instance = createInstance();
    const createMock = vi
      .spyOn((instance as any).client.responses, 'create')
      .mockResolvedValue({ output_text: '{"summary":"s","title":"t"}' } as any);

    const result = await instance.generateObject(multimodalPayload as any);

    const requestPayload = createMock.mock.calls[0][0] as any;
    expect(requestPayload.input).toEqual([
      { content: 'You distil standards.', role: 'developer' },
      {
        content: [
          { text: 'What is wrong in this frame?', type: 'input_text' },
          { detail: 'high', image_url: 'data:image/png;base64,AAAA', type: 'input_image' },
        ],
        role: 'user',
      },
    ]);
    expect(result).toEqual({ summary: 's', title: 't' });
  });

  it('should leave string content untouched', async () => {
    const instance = createInstance();
    const createMock = vi
      .spyOn((instance as any).client.responses, 'create')
      .mockResolvedValue({ output_text: '{"summary":"s","title":"t"}' } as any);

    await instance.generateObject({ ...generateObjectPayload, responseApi: true } as any);

    const requestPayload = createMock.mock.calls[0][0] as any;
    expect(requestPayload.input).toEqual([{ content: 'Generate a handoff', role: 'user' }]);
  });
});

describe('generateObject and the provider Responses switch', () => {
  afterEach(() => {
    vi.clearAllMocks();
  });

  const mockBothEndpoints = (instance: any) => ({
    chatCreate: vi.spyOn(instance.client.chat.completions, 'create').mockResolvedValue({
      choices: [{ message: { content: '{"summary":"s","title":"t"}' } }],
    } as any),
    responsesCreate: vi
      .spyOn(instance.client.responses, 'create')
      .mockResolvedValue({ output_text: '{"summary":"s","title":"t"}' } as any),
  });

  it('should follow the switch held by the runtime when the caller names no mode', async () => {
    const instance = new TestRuntime({ apiKey: 'test', responseApiMode: 'responses' });
    const { chatCreate, responsesCreate } = mockBothEndpoints(instance);

    await instance.generateObject(generateObjectPayload as any);

    expect(responsesCreate).toHaveBeenCalledTimes(1);
    expect(chatCreate).not.toHaveBeenCalled();
  });

  it('should keep structured output on chat completions when the switch is off', async () => {
    const instance = new TestRuntime({ apiKey: 'test', responseApiMode: 'chatCompletion' });
    const { chatCreate, responsesCreate } = mockBothEndpoints(instance);

    await instance.generateObject(generateObjectPayload as any);

    expect(chatCreate).toHaveBeenCalledTimes(1);
    expect(responsesCreate).not.toHaveBeenCalled();
  });

  it('should let the payload mode win over the runtime switch', async () => {
    const instance = new TestRuntime({ apiKey: 'test', responseApiMode: 'responses' });
    const { chatCreate, responsesCreate } = mockBothEndpoints(instance);

    await instance.generateObject({ ...generateObjectPayload, apiMode: 'chatCompletion' } as any);

    expect(chatCreate).toHaveBeenCalledTimes(1);
    expect(responsesCreate).not.toHaveBeenCalled();
  });

  it('should leave the model-name default in charge when nothing set a mode', async () => {
    const instance = new TestRuntime({ apiKey: 'test' });
    const { chatCreate, responsesCreate } = mockBothEndpoints(instance);

    await instance.generateObject(generateObjectPayload as any);

    expect(chatCreate).toHaveBeenCalledTimes(1);
    expect(responsesCreate).not.toHaveBeenCalled();
  });
});

describe('generateObject forced tool-call single attempt', () => {
  afterEach(() => {
    vi.unstubAllEnvs();
    vi.clearAllMocks();
  });

  const createInstance = () => new TestRuntime({ apiKey: 'test' });
  const toolPayload = {
    messages: [{ content: 'Write the persona', role: 'user' as const }],
    model: 'qwen-token-plan/qwen3.8-flash',
    tools: [
      {
        type: 'function' as const,
        function: {
          name: 'commit_user_persona',
          parameters: { properties: { persona: { type: 'string' } }, type: 'object' as const },
        },
      },
    ],
  };
  const textOnlyResponse = {
    choices: [{ finish_reason: 'stop', message: { content: 'A plain-text persona.' } }],
  };
  const toolCallOk = {
    choices: [
      {
        message: {
          tool_calls: [
            {
              function: { arguments: '{"persona":"done"}', name: 'commit_user_persona' },
              id: 'call_1',
              type: 'function',
            },
          ],
        },
      },
    ],
  };

  it('should fail immediately with diagnostics when no tool call is returned', async () => {
    const instance = createInstance();
    const createMock = vi
      .spyOn((instance as any).client.chat.completions, 'create')
      .mockResolvedValueOnce(textOnlyResponse as any)
      .mockResolvedValue(toolCallOk as any);

    await expect(instance.generateObject(toolPayload)).rejects.toMatchObject({
      context: {
        finishReason: 'stop',
        hasTextContent: true,
        model: 'qwen-token-plan/qwen3.8-flash',
        provider: 'testprovider',
      },
      reason: 'no tool calls returned',
    });

    expect(createMock).toHaveBeenCalledTimes(1);
    expect((createMock.mock.calls[0][0] as any).messages).toEqual(toolPayload.messages);
  });

  it('should parse structured JSON written to content when no tool call is returned', async () => {
    const instance = createInstance();
    const createMock = vi
      .spyOn((instance as any).client.chat.completions, 'create')
      .mockResolvedValueOnce({
        choices: [
          {
            finish_reason: 'stop',
            message: { content: '{"persona":"done","tagline":"brief"}' },
          },
        ],
      } as any);

    const result = await instance.generateObject(toolPayload);

    // Same shape as a real tool call: one entry per call, never the bare object.
    expect(result).toEqual([
      { arguments: { persona: 'done', tagline: 'brief' }, name: 'commit_user_persona' },
    ]);
    expect(createMock).toHaveBeenCalledTimes(1);
  });

  it('should not synthesize a tool call from content when several tools were requested', async () => {
    const instance = createInstance();
    const createMock = vi
      .spyOn((instance as any).client.chat.completions, 'create')
      .mockResolvedValueOnce({
        choices: [{ finish_reason: 'stop', message: { content: '{"persona":"done"}' } }],
      } as any);

    await expect(
      instance.generateObject({
        ...toolPayload,
        tools: [
          ...toolPayload.tools,
          {
            function: {
              name: 'other_tool',
              parameters: { properties: { note: { type: 'string' } }, type: 'object' },
            },
            type: 'function',
          },
        ],
      }),
    ).rejects.toMatchObject({
      context: { finishReason: 'stop', hasTextContent: true },
      name: 'StructuredOutputError',
      reason: 'no tool calls returned',
    });
    expect(createMock).toHaveBeenCalledTimes(1);
  });

  it('should reject content that does not satisfy the single tool parameter schema', async () => {
    const instance = createInstance();
    const createMock = vi
      .spyOn((instance as any).client.chat.completions, 'create')
      .mockResolvedValueOnce({
        choices: [{ finish_reason: 'stop', message: { content: '{"persona":123}' } }],
      } as any);

    await expect(instance.generateObject(toolPayload)).rejects.toMatchObject({
      context: { finishReason: 'stop', hasTextContent: true },
      name: 'StructuredOutputError',
      reason: 'no tool calls returned',
    });
    expect(createMock).toHaveBeenCalledTimes(1);
  });

  it('should recover a trailing extra brace in content when no tool call is returned', async () => {
    const instance = createInstance();
    vi.spyOn((instance as any).client.chat.completions, 'create').mockResolvedValueOnce({
      choices: [
        {
          finish_reason: 'stop',
          message: { content: '{"persona":"done"}}' },
        },
      ],
    } as any);

    await expect(instance.generateObject(toolPayload)).resolves.toEqual([
      { arguments: { persona: 'done' }, name: 'commit_user_persona' },
    ]);
  });

  it('should keep the original error when content is invalid JSON', async () => {
    const instance = createInstance();
    const content = '{"persona":"done"';
    const createMock = vi
      .spyOn((instance as any).client.chat.completions, 'create')
      .mockResolvedValueOnce({
        id: 'resp_1',
        choices: [{ finish_reason: 'stop', message: { content } }],
      } as any);

    let caught: any;
    try {
      await instance.generateObject(toolPayload);
    } catch (error) {
      caught = error;
    }

    expect(caught).toMatchObject({
      context: {
        finishReason: 'stop',
        hasTextContent: true,
        model: 'qwen-token-plan/qwen3.8-flash',
        provider: 'testprovider',
        responseId: 'resp_1',
      },
      name: 'StructuredOutputError',
      reason: 'no tool calls returned',
    });
    expect(Object.keys(caught.context).sort()).toEqual([
      'finishReason',
      'hasTextContent',
      'model',
      'provider',
      'responseId',
    ]);
    expect(caught.message).not.toContain('persona');
    expect(caught.context).not.toHaveProperty('jsonErrorSnippet');
    expect(createMock).toHaveBeenCalledTimes(1);
  });

  it('should keep the original error when content parses to an array', async () => {
    const instance = createInstance();
    vi.spyOn((instance as any).client.chat.completions, 'create').mockResolvedValueOnce({
      choices: [{ finish_reason: 'stop', message: { content: '[{"persona":"done"}]' } }],
    } as any);

    await expect(instance.generateObject(toolPayload)).rejects.toMatchObject({
      context: { finishReason: 'stop', hasTextContent: true },
      reason: 'no tool calls returned',
    });
  });

  const invalidJsonResponse = (finishReason = 'stop', args = '{"persona":"broken"') => ({
    choices: [
      {
        finish_reason: finishReason,
        message: {
          tool_calls: [{ function: { arguments: args, name: 'commit_user_persona' }, id: 'c1' }],
        },
      },
    ],
  });

  it('should return valid tool calls after one request', async () => {
    const instance = createInstance();
    const createMock = vi
      .spyOn((instance as any).client.chat.completions, 'create')
      .mockResolvedValueOnce(toolCallOk as any);

    const result = await instance.generateObject(toolPayload);

    expect(result).toEqual([{ arguments: { persona: 'done' }, name: 'commit_user_persona' }]);
    expect(createMock).toHaveBeenCalledTimes(1);
  });

  it('should recover a trailing extra brace after one request', async () => {
    const instance = createInstance();
    const createMock = vi
      .spyOn((instance as any).client.chat.completions, 'create')
      .mockResolvedValueOnce(invalidJsonResponse('tool_calls', '{"persona":"done"}}') as any);

    const result = await instance.generateObject(toolPayload);

    expect(result).toEqual([{ arguments: { persona: 'done' }, name: 'commit_user_persona' }]);
    expect(createMock).toHaveBeenCalledTimes(1);
  });

  it('should throw on the first invalid JSON response with complete parser diagnostics', async () => {
    vi.stubEnv('DEBUG_STRUCTURED_OUTPUT', '1');
    const instance = createInstance();
    const args = '{"persona":"TOP_SECRET_PERSONA_TEXT", "broken"';
    const createMock = vi
      .spyOn((instance as any).client.chat.completions, 'create')
      .mockResolvedValue(invalidJsonResponse('stop', args) as any);

    let caught: any;
    try {
      await instance.generateObject(toolPayload);
    } catch (error) {
      caught = error;
    }

    expect(createMock).toHaveBeenCalledTimes(1);
    expect(caught).toMatchObject({
      context: {
        argumentsLength: args.length,
        finishReason: 'stop',
        truncated: false,
      },
      name: 'StructuredOutputError',
      reason: 'invalid JSON in tool arguments',
    });
    expect(caught.message).not.toContain('TOP_SECRET_PERSONA_TEXT');
    expect(caught.context.jsonErrorMessage).toEqual(expect.any(String));
    expect(caught.context.jsonErrorSnippet).toContain('TOP_SECRET_PERSONA_TEXT');
    expect(caught.context.jsonErrorSnippet).toContain('<<<HERE>>>');
    expect(caught.context).not.toHaveProperty('attempts');
  });

  it('should throw on the first truncated invalid JSON response and preserve diagnostics', async () => {
    const instance = createInstance();
    const args = '{"persona":"broken"';
    const createMock = vi
      .spyOn((instance as any).client.chat.completions, 'create')
      .mockResolvedValue(invalidJsonResponse('length', args) as any);

    const error = await instance.generateObject(toolPayload).catch((caught: unknown) => caught);

    expect(error).toMatchObject({
      context: {
        argumentsLength: args.length,
        finishReason: 'length',
        truncated: true,
      },
      reason: 'invalid JSON in tool arguments',
    });
    expect(createMock).toHaveBeenCalledTimes(1);
    expect((error as any).context).not.toHaveProperty('attempts');
  });

  it('should not retry valid JSON that is not an object', async () => {
    const instance = createInstance();
    const createMock = vi
      .spyOn((instance as any).client.chat.completions, 'create')
      .mockResolvedValue(invalidJsonResponse('stop', '["not-an-object"]') as any);

    await expect(instance.generateObject(toolPayload)).rejects.toMatchObject({
      context: {
        argumentsLength: '["not-an-object"]'.length,
        finishReason: 'stop',
        truncated: false,
      },
      reason: 'JSON object required for tool arguments',
    });
    expect(createMock).toHaveBeenCalledTimes(1);
  });

  it('should throw on the first missing function call through the Responses API path', async () => {
    const instance = createInstance();
    const createMock = vi.spyOn((instance as any).client.responses, 'create').mockResolvedValue({
      id: 'resp_1',
      output: [{ type: 'message' }],
      status: 'completed',
    } as any);

    await expect(
      instance.generateObject({ ...toolPayload, responseApi: true }),
    ).rejects.toMatchObject({
      context: {
        model: 'qwen-token-plan/qwen3.8-flash',
        outputTypes: ['message'],
        provider: 'testprovider',
        responseId: 'resp_1',
        status: 'completed',
      },
      reason: 'no tool calls returned',
    });
    expect(createMock).toHaveBeenCalledTimes(1);
  });

  it('should throw on the first invalid JSON through the Responses API path with diagnostics', async () => {
    vi.stubEnv('DEBUG_STRUCTURED_OUTPUT', '1');
    const instance = createInstance();
    const args = '{"persona":"TOP_SECRET_RESPONSES_TEXT", "broken"';
    const invalidResponse = {
      incomplete_details: { reason: 'max_output_tokens' },
      output: [{ arguments: args, name: 'commit_user_persona', type: 'function_call' }],
      status: 'incomplete',
    };
    const createMock = vi
      .spyOn((instance as any).client.responses, 'create')
      .mockResolvedValue(invalidResponse as any);

    let caught: any;
    try {
      await instance.generateObject({ ...toolPayload, responseApi: true });
    } catch (error) {
      caught = error;
    }

    expect(createMock).toHaveBeenCalledTimes(1);
    expect(caught).toMatchObject({
      context: {
        argumentsLength: args.length,
        finishReason: 'incomplete',
        incompleteReason: 'max_output_tokens',
        truncated: true,
      },
      reason: 'invalid JSON in tool arguments',
    });
    expect(caught.context.jsonErrorMessage).toEqual(expect.any(String));
    expect(caught.context.jsonErrorSnippet).toContain('TOP_SECRET_RESPONSES_TEXT');
    expect(caught.context.jsonErrorSnippet).toContain('<<<HERE>>>');
    expect(caught.context).not.toHaveProperty('attempts');
  });
});
