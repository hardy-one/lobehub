import type { ChatCompletionTool } from '@lobechat/model-runtime';
import { describe, expect, it } from 'vitest';
import type { ZodType } from 'zod';
import { ZodError } from 'zod';

import { conclusionStepSchema, dimensionsStepSchema } from '../schemas/personality';
import { indicatorJudgementStepSchema } from '../schemas/personalityIndicators';
import { parsePersonalityToolOutput, personalityTools } from './personalityTools';

interface ObjectSchema {
  items?: ObjectSchema;
  properties?: Record<string, ObjectSchema>;
  required?: string[];
  type?: string;
}

const parametersOf = (tool: ChatCompletionTool): ObjectSchema =>
  tool.function.parameters as ObjectSchema;

describe('personality tool definitions', () => {
  it('defines one named function tool for each personality call', () => {
    expect(Object.values(personalityTools)).toHaveLength(3);
    expect(
      Object.values(personalityTools)
        .map((tool) => tool.function.name)
        .sort(),
    ).toEqual(['personality_conclusion', 'personality_dimensions', 'personality_indicators']);

    for (const tool of Object.values(personalityTools)) {
      expect(tool.type).toBe('function');
      expect(tool.function.description).toBeTruthy();
      expect(parametersOf(tool).type).toBe('object');
      expect(parametersOf(tool)).not.toHaveProperty('$schema');
      expect(tool).not.toHaveProperty('strict');
      expect(tool.function.strict).toBe(false);
    }
  });

  it('keeps optional zod fields optional in non-strict tool parameters', () => {
    const indicator = parametersOf(personalityTools.indicators).properties?.judgements?.items;
    expect(indicator?.required).toEqual(['code', 'indicatorId', 'rationale']);
    expect(indicator?.required).not.toEqual(
      expect.arrayContaining(['messageId', 'quote', 'sourceId']),
    );

    const dimension = parametersOf(personalityTools.dimensions).properties?.dimensions?.items;
    expect(dimension?.required).toEqual(['clarity', 'dimension', 'evidence', 'lean', 'trend']);
    const evidence = dimension?.properties?.evidence?.items;
    expect(evidence?.required).toEqual(['quote', 'rationale']);
    expect(evidence?.required).not.toEqual(
      expect.arrayContaining(['capturedAt', 'messageId', 'sourceId']),
    );

    expect(parametersOf(personalityTools.conclusion).properties?.conclusion?.type).toBe('string');
    expect(parametersOf(personalityTools.conclusion).required).toEqual(['conclusion']);
  });
});

describe('personality tool result parsing', () => {
  it('parses tool-call arrays and direct objects with the existing zod schemas', () => {
    const cases: Array<{
      args: unknown;
      schema: ZodType;
      tool: ChatCompletionTool;
    }> = [
      {
        args: {
          judgements: [
            { code: 'n/a', indicatorId: 'C4-a', rationale: 'The opportunity cue is absent.' },
          ],
        },
        schema: indicatorJudgementStepSchema,
        tool: personalityTools.indicators,
      },
      {
        args: {
          dimensions: [
            { clarity: 'clear', dimension: 'EI', evidence: [], lean: 'I', trend: 'same' },
            { clarity: 'clear', dimension: 'SN', evidence: [], lean: 'N', trend: 'same' },
            { clarity: 'clear', dimension: 'TF', evidence: [], lean: 'T', trend: 'same' },
            { clarity: 'clear', dimension: 'JP', evidence: [], lean: 'J', trend: 'same' },
          ],
        },
        schema: dimensionsStepSchema,
        tool: personalityTools.dimensions,
      },
      {
        args: { conclusion: 'User is deliberate and systems-oriented.' },
        schema: conclusionStepSchema,
        tool: personalityTools.conclusion,
      },
    ];

    for (const { args, schema, tool } of cases) {
      const name = tool.function.name;

      expect(
        parsePersonalityToolOutput(
          schema,
          [
            { arguments: { unexpected: true }, name: 'wrong_tool' },
            { arguments: JSON.stringify(args), name },
          ],
          name,
          'layer-personality',
          'gpt-mock',
        ),
      ).toEqual(args);
      expect(
        parsePersonalityToolOutput(
          schema,
          [{ arguments: args, name }],
          name,
          'layer-personality',
          'gpt-mock',
        ),
      ).toEqual(args);
      expect(
        parsePersonalityToolOutput(
          schema,
          { arguments: args, name },
          name,
          'layer-personality',
          'gpt-mock',
        ),
      ).toEqual(args);
      expect(
        parsePersonalityToolOutput(schema, args, name, 'layer-personality', 'gpt-mock'),
      ).toEqual(args);
    }
  });

  it('treats malformed JSON tool arguments as a schema failure instead of a SyntaxError', () => {
    expect(() =>
      parsePersonalityToolOutput(
        indicatorJudgementStepSchema,
        [{ arguments: '{not valid json', name: 'personality_indicators' }],
        'personality_indicators',
        'layer-personality',
        'gpt-mock',
      ),
    ).toThrow(ZodError);
  });

  it('rejects a wrong tool name even when its arguments match the target schema', () => {
    expect(() =>
      parsePersonalityToolOutput(
        conclusionStepSchema,
        [
          {
            arguments: { conclusion: 'The model used the wrong tool name.' },
            name: 'personality_dimensions',
          },
        ],
        'personality_conclusion',
        'layer-personality',
        'gpt-mock',
      ),
    ).toThrow(ZodError);
  });

  it('parses an unnamed compatibility item when its arguments match the target schema', () => {
    const args = { conclusion: 'The model omitted the tool name.' };

    expect(
      parsePersonalityToolOutput(
        conclusionStepSchema,
        [{ arguments: args }],
        'personality_conclusion',
        'layer-personality',
        'gpt-mock',
      ),
    ).toEqual(args);
  });
});
