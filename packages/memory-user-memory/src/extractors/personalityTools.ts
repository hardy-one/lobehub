import type { ChatCompletionTool } from '@lobechat/model-runtime';
import { z } from 'zod';

import { conclusionStepSchema, dimensionsStepSchema } from '../schemas/personality';
import { indicatorJudgementStepSchema } from '../schemas/personalityIndicators';
import { parseModelOutput } from './base';

export type PersonalityToolName =
  'personality_conclusion' | 'personality_dimensions' | 'personality_indicators';

const toToolParameters = (schema: z.ZodTypeAny): ChatCompletionTool['function']['parameters'] => {
  const parameters = z.toJSONSchema(schema, { target: 'draft-7' }) as Record<string, unknown>;
  delete parameters.$schema;

  return parameters as ChatCompletionTool['function']['parameters'];
};

const createTool = (
  name: PersonalityToolName,
  description: string,
  schema: z.ZodTypeAny,
): ChatCompletionTool => ({
  function: {
    description,
    name,
    parameters: toToolParameters(schema),
    strict: false,
  },
  type: 'function',
});

export const personalityTools = {
  conclusion: createTool(
    'personality_conclusion',
    'Submit the written personality conclusion for the current round.',
    conclusionStepSchema,
  ),
  dimensions: createTool(
    'personality_dimensions',
    'Submit the four MBTI dimension judgements for the current personality round.',
    dimensionsStepSchema,
  ),
  indicators: createTool(
    'personality_indicators',
    'Submit one behavioural-indicator judgement per requested indicator for the current personality window.',
    indicatorJudgementStepSchema,
  ),
} satisfies Record<string, ChatCompletionTool>;

interface PersonalityToolCall {
  arguments?: unknown;
  name?: string;
}

const isToolCall = (value: unknown): value is PersonalityToolCall =>
  typeof value === 'object' && value !== null && 'arguments' in value;

const decodeToolArguments = (value: unknown): unknown => {
  if (typeof value !== 'string') return value;

  try {
    return JSON.parse(value || '{}');
  } catch {
    return undefined;
  }
};

export const parsePersonalityToolOutput = <T>(
  schema: z.ZodType<T, unknown>,
  result: unknown,
  toolName: string,
  agent: string,
  model: string,
): T => {
  let output = result;

  if (Array.isArray(result)) {
    const calls = result.filter(isToolCall);
    const namedMatch = toolName ? calls.find((item) => item.name === toolName) : undefined;
    const unnamedMatch = calls.find(
      (item) => typeof item.name !== 'string' || item.name.trim() === '',
    );
    const call = namedMatch ?? unnamedMatch;
    output = decodeToolArguments(call?.arguments);
  } else if (isToolCall(result) && result.name === toolName) {
    output = decodeToolArguments(result.arguments);
  }

  return parseModelOutput(schema, output || {}, agent, model);
};
