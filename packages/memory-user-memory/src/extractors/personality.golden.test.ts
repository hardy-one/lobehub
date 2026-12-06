import type { ModelRuntime } from '@lobechat/model-runtime';
import {
  PERSONALITY_BIG_FIVE_FACETS,
  type PersonalityBigFiveFacet,
  type PersonalityCognitiveFunction,
  type UserPersonalityDocument,
} from '@lobechat/types';
import { describe, expect, it, vi } from 'vitest';

import { personalityDocumentFixture } from '../../../types/src/userMemory/__tests__/personality.fixture';
import {
  buildPersonalityBigFivePrompt,
  buildPersonalityMbtiPrompt,
  personalityConclusionPrompt,
  personalityPrompt,
  toPreviousBigFiveProfile,
  toPreviousMbtiProfile,
} from '../prompts/layers/personality';
import { UserPersonalityDocumentSchema } from '../schemas/personality';
import { PersonalityExtractor, type PersonalityV3ExtractorOptions } from './personality';

vi.mock('@lobechat/context-engine', () => ({
  renderPlaceholderTemplate: (template: string, values: Record<string, unknown>) =>
    template.replaceAll(/\{\{\s*(\w+)\s*\}\}/g, (_match, key: string) => {
      const value = values[key];
      if (Array.isArray(value)) return value.join(', ');
      return value === undefined || value === null ? '' : String(value);
    }),
}));

const capturedAt = '2026-12-06T09:00:00.000Z';
const sourceIds = ['source_round_current'];
const messageIds = ['msg_round_current'];
const previousMessageId = 'msg_previous_round';
const previousSourceId = 'source_previous_round';
const material =
  '<recent_messages id="msg_round_current">I plan each release in small steps and double-check every number before I ship.</recent_messages>';

const options: PersonalityV3ExtractorOptions = {
  language: 'English',
  messageIds,
  recentMessages: material,
  retrievedContexts: [
    '<user_memories><user_memories_activity>I keep a checklist.</user_memories_activity></user_memories>',
  ],
  retrievedIdentitiesContext: '<user_memories_identities />',
  sourceIds,
};

const INTJ_STRENGTHS: Record<PersonalityCognitiveFunction, number> = {
  Fe: 2,
  Fi: 4,
  Ne: 3,
  Ni: 5,
  Se: 3.5,
  Si: 1.5,
  Te: 4.5,
  Ti: 2.5,
};

const ESTJ_STRENGTHS: Record<PersonalityCognitiveFunction, number> = {
  Fe: 1.5,
  Fi: 3.5,
  Ne: 4,
  Ni: 2,
  Se: 2.5,
  Si: 4.5,
  Te: 5,
  Ti: 3,
};

const evidence = (trait: string) => ({
  capturedAt,
  messageId: messageIds[0],
  quote: `User checked ${trait} before shipping.`,
  rationale: `User says they checked ${trait} before shipping, which supports ${trait}.`,
  sourceId: sourceIds[0],
});

const bigFiveOutput = (
  args: {
    evidence?: 'empty' | 'foreign' | 'valid';
    score?: (facet: PersonalityBigFiveFacet) => number;
  } = {},
) => ({
  facets: PERSONALITY_BIG_FIVE_FACETS.map((facet) => {
    const mode = args.evidence ?? 'valid';
    const item = evidence(`facet ${facet}`);

    return {
      confidence: 0.6,
      evidence:
        mode === 'empty'
          ? []
          : [mode === 'foreign' ? { ...item, messageId: 'msg_from_another_round' } : item],
      facet,
      score: args.score?.(facet) ?? 40 + Number(facet.slice(1)) * 3,
    };
  }),
});

const mbtiOutput = (
  args: {
    evidence?: 'empty' | 'foreign' | 'valid';
    strengths?: Record<PersonalityCognitiveFunction, number>;
  } = {},
) => ({
  cognitiveFunctions: (
    Object.entries(args.strengths ?? INTJ_STRENGTHS) as Array<
      [PersonalityCognitiveFunction, number]
    >
  ).map(([functionName, strength]) => {
    const mode = args.evidence ?? 'valid';
    const item = evidence(`function ${functionName}`);

    return {
      confidence: 0.7,
      evidence:
        mode === 'empty'
          ? []
          : [mode === 'foreign' ? { ...item, messageId: 'msg_from_another_round' } : item],
      function: functionName,
      strength,
    };
  }),
});

const previousProfile = (): UserPersonalityDocument => {
  const document = structuredClone(personalityDocumentFixture);
  document.bigFive.facets = document.bigFive.facets.map((facet, index) => ({
    ...facet,
    evidence: [
      {
        ...facet.evidence[0],
        messageIds: [previousMessageId],
        quote: `previous quote for ${facet.facet}`,
        sourceIds: [previousSourceId],
      },
    ],
    score: 12 + index,
  }));
  return document;
};

interface RuntimePlan {
  bigFive?: () => unknown;
  conclusion?: Array<() => unknown>;
  mbti?: () => unknown;
}

const createRuntime = (plan: RuntimePlan) => {
  const calls: Array<{
    messages: Array<{ content: string; role: string }>;
    schema?: { name?: string; strict?: boolean };
  }> = [];
  let conclusionIndex = 0;
  let inFlight = 0;
  let maxInFlight = 0;

  const generateObject = vi.fn(async (payload: (typeof calls)[number]) => {
    calls.push(payload);
    const name = payload.schema?.name;

    if (name === 'personality_big_five' || name === 'personality_mbti') {
      inFlight += 1;
      maxInFlight = Math.max(maxInFlight, inFlight);
      try {
        const handler = name === 'personality_big_five' ? plan.bigFive : plan.mbti;
        if (!handler) throw new Error(`No ${name} handler in this test.`);
        return await handler();
      } finally {
        inFlight -= 1;
      }
    }

    if (name === 'personality_conclusion') {
      const handler = plan.conclusion?.[conclusionIndex++];
      return handler ? handler() : { conclusion: 'User is deliberate and systems-oriented.' };
    }

    throw new Error(`Unexpected schema ${String(name)}.`);
  });

  return {
    calls,
    runtime: { generateObject } as unknown as ModelRuntime,
    maxInFlight: () => maxInFlight,
  };
};

const extractorFor = (runtime: ModelRuntime) =>
  new PersonalityExtractor({
    agent: 'layer-personality',
    model: 'gpt-mock',
    modelRuntime: runtime,
  });

const userContent = (call: { messages: Array<{ content: string; role: string }> }) =>
  call.messages
    .filter((message) => message.role === 'user')
    .map((message) => message.content)
    .join('\n');

const allContent = (call: { messages: Array<{ content: string; role: string }> }) =>
  call.messages.map((message) => message.content).join('\n');

describe('personality extraction v3 prompt contract', () => {
  it('measures items only and keeps aggregate derivation out of the model contract', () => {
    expect(personalityPrompt).toContain('Call A — Big Five facet measurement');
    expect(personalityPrompt).toContain('Call B — cognitive-function measurement');
    expect(personalityPrompt).toContain('Never output any of those aggregate values');
    expect(personalityPrompt).toContain('NEVER invent');
    expect(personalityPrompt).toContain('Only User’s own genuine conversation utterances');
    expect(personalityPrompt).toContain(
      'Begin every rationale with the exact token phrase `User says `',
    );
    expect(personalityConclusionPrompt).toContain('Do NOT restate specific numbers');
    expect(personalityConclusionPrompt).toContain('at or below 200 tokens');
    expect(personalityConclusionPrompt).not.toContain('{{ recentMessages }}');
    expect(personalityConclusionPrompt).not.toContain('{{ retrievedContext }}');
  });
});

describe('personality extraction v3', () => {
  it('runs calls A and B in parallel and writes call C from the merged measurement only', async () => {
    const { runtime, calls, maxInFlight } = createRuntime({
      bigFive: () => bigFiveOutput(),
      mbti: () => mbtiOutput(),
    });
    const extractor = extractorFor(runtime);

    const result = await extractor.structuredCall(options);

    expect(calls.map((call) => call.schema?.name)).toEqual([
      'personality_big_five',
      'personality_mbti',
      'personality_conclusion',
    ]);
    expect(maxInFlight()).toBe(2);
    expect(UserPersonalityDocumentSchema.safeParse(result.document).success).toBe(true);
    expect(result.document.mbti.type).toBe('INTJ');
    expect(result.sources).toEqual({ bigFive: 'fresh', mbti: 'fresh' });
    expect(result.reasoning).toContain('INTJ');

    const conclusionCall = calls[2];
    const conclusionText = allContent(conclusionCall);
    expect(conclusionText).toContain('MERGED MEASUREMENT');
    expect(conclusionText).toContain('"bigFive"');
    expect(conclusionText).toContain('"mbti"');
    expect(conclusionText).not.toContain(material);
    expect(conclusionText).not.toContain(messageIds[0]);
    expect(conclusionText).not.toContain(sourceIds[0]);
  });

  it('accepts the service material envelope and still renders the material into calls A and B', async () => {
    const { runtime, calls } = createRuntime({
      bigFive: () => bigFiveOutput(),
      mbti: () => mbtiOutput(),
    });
    const extractor = extractorFor(runtime);

    const result = await extractor.structuredCall({
      material: options,
      previousProfile: null,
    });

    expect(result.sources).toEqual({ bigFive: 'fresh', mbti: 'fresh' });
    expect(userContent(calls[0])).toContain('CALL A');
    expect(userContent(calls[1])).toContain('CALL B');
    expect(allContent(calls[0])).toContain(material);
    expect(allContent(calls[1])).toContain(material);
    expect(allContent(calls[2])).not.toContain(material);
  });

  it('derives aspects, domains, levels, type and positions in code', async () => {
    const { runtime } = createRuntime({
      bigFive: () => bigFiveOutput({ score: () => 30 }),
      mbti: () => mbtiOutput(),
    });
    const extractor = extractorFor(runtime);

    const result = await extractor.structuredCall(options);

    expect(result.document.bigFive.aspects).toHaveLength(10);
    expect(result.document.bigFive.domains).toHaveLength(5);
    for (const aspect of result.document.bigFive.aspects ?? []) {
      expect(aspect.score).toBe(30);
    }
    for (const domain of result.document.bigFive.domains) {
      expect(domain.score).toBe(30);
      expect(domain.level).toBe('low');
    }
    expect(result.document.mbti.cognitiveFunctions.map((item) => item.function)).toEqual([
      'Ni',
      'Te',
      'Fi',
      'Se',
      'Ne',
      'Ti',
      'Fe',
      'Si',
    ]);
  });

  it('feeds only previous scores and evidence, never ids or derived values', async () => {
    const previous = previousProfile();
    const { runtime, calls } = createRuntime({
      bigFive: () => bigFiveOutput(),
      mbti: () => mbtiOutput(),
    });
    const extractor = extractorFor(runtime);

    await extractor.structuredCall({ ...options, previousProfile: previous });

    const bigFivePrompt = userContent(calls[0]);
    const mbtiPrompt = userContent(calls[1]);

    expect(bigFivePrompt).not.toContain(previousMessageId);
    expect(bigFivePrompt).not.toContain(previousSourceId);
    expect(bigFivePrompt).not.toContain('capturedAt');
    expect(bigFivePrompt).not.toContain('"level"');
    expect(bigFivePrompt).not.toContain('"aspect"');
    expect(bigFivePrompt).not.toContain(previous.mbti.type);

    expect(mbtiPrompt).not.toContain(previousMessageId);
    expect(mbtiPrompt).not.toContain(previousSourceId);
    expect(mbtiPrompt).not.toContain('capturedAt');
    expect(mbtiPrompt).not.toContain('"type"');
    expect(mbtiPrompt).not.toContain('"position"');

    const previousBigFive = toPreviousBigFiveProfile(previous);
    const previousMbti = toPreviousMbtiProfile(previous);
    expect(Object.keys(previousBigFive.facets[0] ?? {})).toEqual([
      'confidence',
      'evidence',
      'facet',
      'score',
    ]);
    expect(Object.keys(previousMbti.cognitiveFunctions[0] ?? {})).toEqual([
      'confidence',
      'evidence',
      'function',
      'strength',
    ]);
    expect(buildPersonalityBigFivePrompt(previous)).toContain('PREVIOUS ROUND BIG FIVE');
    expect(buildPersonalityMbtiPrompt(previous)).toContain('PREVIOUS ROUND COGNITIVE FUNCTIONS');
  });

  it('aborts when A succeeds, B fails and there is no previous profile', async () => {
    const { runtime, calls } = createRuntime({
      bigFive: () => bigFiveOutput(),
      mbti: () => mbtiOutput({ evidence: 'empty' }),
    });
    const extractor = extractorFor(runtime);

    await expect(extractor.structuredCall(options)).rejects.toThrow(/aborted/i);
    expect(calls.some((call) => call.schema?.name === 'personality_conclusion')).toBe(false);
  });

  it('carries over only the failed Big Five path and keeps the fresh MBTI result', async () => {
    const previous = previousProfile();
    const { runtime } = createRuntime({
      bigFive: () => bigFiveOutput({ evidence: 'empty' }),
      mbti: () => mbtiOutput({ strengths: ESTJ_STRENGTHS }),
    });
    const extractor = extractorFor(runtime);

    const result = await extractor.structuredCall({
      ...options,
      previousProfile: previous,
    });

    expect(result.sources).toEqual({ bigFive: 'carried-over', mbti: 'fresh' });
    const carriedFacet = result.document.bigFive.facets.find((facet) => facet.facet === 'O1');
    const previousFacet = previous.bigFive.facets.find((facet) => facet.facet === 'O1');
    expect(carriedFacet?.score).toBe(previousFacet?.score);
    expect(carriedFacet?.evidence[0]?.quote).toBe('previous quote for O1');
    expect(result.document.mbti.type).toBe('ESTJ');
    expect(result.document.mbti.type).not.toBe(previous.mbti.type);
  });

  it('carries over only the failed MBTI path and keeps the fresh Big Five result', async () => {
    const previous = previousProfile();
    const { runtime } = createRuntime({
      bigFive: () => bigFiveOutput({ score: () => 70 }),
      mbti: () => mbtiOutput({ evidence: 'empty' }),
    });
    const extractor = extractorFor(runtime);

    const result = await extractor.structuredCall({
      ...options,
      previousProfile: previous,
    });

    expect(result.sources).toEqual({ bigFive: 'fresh', mbti: 'carried-over' });
    expect(result.document.bigFive.facets[0]?.score).toBe(70);
    expect(result.document.bigFive.domains[0]?.level).toBe('high');
    expect(result.document.mbti.type).toBe(previous.mbti.type);
  });

  it('aborts when both measurement paths fail even with a previous profile', async () => {
    const { runtime, calls } = createRuntime({
      bigFive: () => bigFiveOutput({ evidence: 'empty' }),
      mbti: () => mbtiOutput({ evidence: 'empty' }),
    });
    const extractor = extractorFor(runtime);

    await expect(
      extractor.structuredCall({
        ...options,
        previousProfile: previousProfile(),
      }),
    ).rejects.toThrow(/aborted/i);
    expect(calls.some((call) => call.schema?.name === 'personality_conclusion')).toBe(false);
  });

  it('drops a measurement that cites a message id outside this round', async () => {
    const { runtime } = createRuntime({
      bigFive: () => bigFiveOutput({ evidence: 'foreign' }),
      mbti: () => mbtiOutput(),
    });
    const extractor = extractorFor(runtime);

    await expect(extractor.structuredCall(options)).rejects.toThrow(/messageId outside this round/);
  });

  it('retries the conclusion once with the same input and accepts the shorter retry', async () => {
    const longConclusion = 'pattern '.repeat(600);
    const shortConclusion = 'User is deliberate and systems-oriented.';
    const { runtime, calls } = createRuntime({
      bigFive: () => bigFiveOutput(),
      conclusion: [() => ({ conclusion: longConclusion }), () => ({ conclusion: shortConclusion })],
      mbti: () => mbtiOutput(),
    });
    const extractor = extractorFor(runtime);

    const result = await extractor.structuredCall(options);

    expect(calls).toHaveLength(4);
    expect(calls[2]?.messages).toEqual(calls[3]?.messages);
    expect(calls[2]?.schema).toEqual(calls[3]?.schema);
    expect(result.document.conclusion).toBe(shortConclusion);
  });

  it('aborts after one conclusion retry that is still over the token ceiling', async () => {
    const longConclusion = 'pattern '.repeat(600);
    const { runtime, calls } = createRuntime({
      bigFive: () => bigFiveOutput(),
      conclusion: [() => ({ conclusion: longConclusion }), () => ({ conclusion: longConclusion })],
      mbti: () => mbtiOutput(),
    });
    const extractor = extractorFor(runtime);

    await expect(extractor.structuredCall(options)).rejects.toThrow(/after one retry/i);
    expect(calls).toHaveLength(4);
  });
});
