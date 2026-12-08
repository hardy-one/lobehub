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
  buildPersonalityConclusionPrompt,
  buildPersonalityMbtiPrompt,
  personalityConclusionPrompt,
  personalityPrompt,
  toPreviousBigFiveProfile,
  toPreviousMbtiProfile,
} from '../prompts/layers/personality';
import { UserPersonalityDocumentSchema } from '../schemas/personality';
import { deriveStackFromType } from '../schemas/personalityStack';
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
    rationale?: (facet: PersonalityBigFiveFacet) => string;
    score?: (facet: PersonalityBigFiveFacet) => number;
  } = {},
) => ({
  facets: PERSONALITY_BIG_FIVE_FACETS.map((facet) => {
    const mode = args.evidence ?? 'valid';
    const base = evidence(`facet ${facet}`);
    const item = {
      ...base,
      rationale: args.rationale?.(facet) ?? base.rationale,
    };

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
        rationale: `User says the previous quote for ${facet.facet} describes a stable habit.`,
        sourceIds: [previousSourceId],
      },
    ],
    score: 12 + index,
  }));
  document.mbti.cognitiveFunctions = document.mbti.cognitiveFunctions.map((assessment) => ({
    ...assessment,
    evidence: [
      {
        ...assessment.evidence[0],
        messageIds: [previousMessageId],
        quote: `previous quote for ${assessment.function}`,
        rationale: `User says the previous quote for ${assessment.function} describes a stable pattern.`,
        sourceIds: [previousSourceId],
      },
    ],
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
    model?: string;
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
    expect(personalityConclusionPrompt).not.toContain('200 tokens');
    expect(
      buildPersonalityConclusionPrompt({
        bigFive: { aspects: [], domains: [], facets: [] },
        mbti: { cognitiveFunctions: [], type: 'INTJ' },
      }),
    ).toContain('Write three to five sentences (at most 300 words)');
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

  it('keeps an assistant-attributed quotation out of the finalized document', async () => {
    const assistantQuote = 'Assistant: I will double-check every number before shipping.';
    const { runtime, calls } = createRuntime({
      bigFive: () => {
        const output = bigFiveOutput();
        output.facets[0]!.evidence = [
          {
            ...output.facets[0]!.evidence[0]!,
            quote: assistantQuote,
            rationale: 'User says the assistant checked every number before shipping.',
          },
        ];
        return output;
      },
      mbti: () => mbtiOutput(),
    });
    const extractor = extractorFor(runtime);

    const result = await extractor.structuredCall(options);

    const quotes = [
      ...result.document.bigFive.facets.flatMap((facet) =>
        facet.evidence.map((item) => item.quote),
      ),
      ...result.document.mbti.cognitiveFunctions.flatMap((assessment) =>
        assessment.evidence.map((item) => item.quote),
      ),
    ];
    expect(quotes).not.toContain(assistantQuote);
    expect(result.document.bigFive.facets[0]?.evidence).toEqual([]);
    expect(result.document.bigFive.facets[0]?.confidence).toBeLessThanOrEqual(0.2);
    expect(calls).toHaveLength(3);
  });

  it('falls back to the previous revision when a fresh path loses all attributed evidence', async () => {
    const previous = previousProfile();
    const { runtime, calls } = createRuntime({
      bigFive: () =>
        bigFiveOutput({
          rationale: () => 'Assistant says the checking habit was shown in the reply.',
        }),
      mbti: () => mbtiOutput(),
    });
    const extractor = extractorFor(runtime);

    const result = await extractor.structuredCall({
      ...options,
      previousProfile: previous,
    });

    expect(result.sources).toEqual({ bigFive: 'carried-over', mbti: 'fresh' });
    expect(result.document.bigFive.facets[0]?.score).toBe(previous.bigFive.facets[0]?.score);
    expect(result.document.bigFive.facets[0]?.evidence[0]?.quote).toBe('previous quote for O1');
    expect(calls).toHaveLength(3);
  });

  it('aborts when a fresh path loses all attributed evidence and no previous revision exists', async () => {
    const { runtime, calls } = createRuntime({
      bigFive: () =>
        bigFiveOutput({
          rationale: () => 'Assistant says the checking habit was shown in the reply.',
        }),
      mbti: () => mbtiOutput(),
    });
    const extractor = extractorFor(runtime);

    await expect(extractor.structuredCall(options)).rejects.toThrow(/no user-attributed evidence/i);
    expect(calls.some((call) => call.schema?.name === 'personality_conclusion')).toBe(false);
  });

  it('returns a conclusion over 300 words without retrying or throwing', async () => {
    const longConclusion = Array.from({ length: 400 }, () => 'pattern').join(' ');
    const { runtime, calls } = createRuntime({
      bigFive: () => bigFiveOutput(),
      conclusion: [() => ({ conclusion: longConclusion })],
      mbti: () => mbtiOutput(),
    });
    const extractor = extractorFor(runtime);

    const result = await extractor.structuredCall(options);

    expect(calls).toHaveLength(3);
    expect(result.document.conclusion).toBe(longConclusion);
  });
});

/** Si 5 / Te 4 — the stored ISTJ baseline the hysteresis tests compare against. */
const ISTJ_STRENGTHS: Record<PersonalityCognitiveFunction, number> = {
  Fe: 1,
  Fi: 3,
  Ne: 2,
  Ni: 0.5,
  Se: 1.5,
  Si: 5,
  Te: 4,
  Ti: 1,
};

const istjPreviousProfile = (): UserPersonalityDocument => {
  const document = previousProfile();
  document.mbti.cognitiveFunctions = deriveStackFromType('ISTJ').map(
    ({ function: functionName, position }) => {
      const assessment = document.mbti.cognitiveFunctions.find(
        (item) => item.function === functionName,
      );
      if (!assessment) throw new Error(`The fixture is missing ${functionName}.`);

      return { ...assessment, position, strength: ISTJ_STRENGTHS[functionName] };
    },
  );
  document.mbti.type = 'ISTJ';

  return document;
};

const strengthsOf = (document: UserPersonalityDocument) =>
  new Map(document.mbti.cognitiveFunctions.map((item) => [item.function, item.strength]));

describe('personality stability rules', () => {
  it('carries over a facet the model scored without evidence instead of storing its guess', async () => {
    const previous = previousProfile();
    const { runtime } = createRuntime({
      bigFive: () => {
        const output = bigFiveOutput();
        // What a model returns when it has nothing to quote for this facet.
        output.facets[0]!.evidence = [];
        output.facets[0]!.score = 50;
        return output;
      },
      mbti: () => mbtiOutput(),
    });

    const result = await extractorFor(runtime).structuredCall({
      ...options,
      previousProfile: previous,
    });

    const stored = result.document.bigFive.facets.find((facet) => facet.facet === 'O1');
    const inherited = previous.bigFive.facets.find((facet) => facet.facet === 'O1');

    expect(stored?.score).toBe(inherited?.score);
    expect(stored?.score).not.toBe(50);
    expect(stored?.evidence[0]?.quote).toBe('previous quote for O1');
    expect(result.carriedOver.facets).toEqual(['O1']);
    // Only the one item came from the previous revision; this half was still measured.
    expect(result.sources.bigFive).toBe('fresh');
  });

  it('floors an unsupported facet at the scale midpoint when there is no previous revision', async () => {
    const { runtime } = createRuntime({
      bigFive: () => {
        const output = bigFiveOutput();
        output.facets[0]!.evidence = [];
        output.facets[0]!.score = 91;
        return output;
      },
      mbti: () => mbtiOutput(),
    });

    const result = await extractorFor(runtime).structuredCall(options);

    expect(result.document.bigFive.facets[0]?.score).toBe(50);
    expect(result.carriedOver.facets).toEqual([]);
    expect(result.unmeasured.facets).toEqual(['O1']);
  });

  it('carries over a cognitive-function strength the model scored without evidence', async () => {
    const previous = previousProfile();
    const { runtime } = createRuntime({
      bigFive: () => bigFiveOutput(),
      mbti: () => {
        const output = mbtiOutput();
        const si = output.cognitiveFunctions.find((item) => item.function === 'Si');
        if (!si) throw new Error('The fixture is missing Si.');
        si.evidence = [];
        si.strength = 0;
        return output;
      },
    });

    const result = await extractorFor(runtime).structuredCall({
      ...options,
      previousProfile: previous,
    });

    const stored = strengthsOf(result.document).get('Si');
    const inherited = strengthsOf(previous).get('Si');

    expect(stored).toBe(inherited);
    expect(stored).not.toBe(0);
    expect(result.carriedOver.functions).toEqual(['Si']);
    expect(result.sources.mbti).toBe('fresh');
  });

  it('keeps the stored type when the new dominant function leads by one point', async () => {
    const previous = istjPreviousProfile();
    const { runtime } = createRuntime({
      bigFive: () => bigFiveOutput(),
      mbti: () => mbtiOutput({ strengths: { ...ISTJ_STRENGTHS, Si: 4, Te: 5 } }),
    });

    const result = await extractorFor(runtime).structuredCall({
      ...options,
      previousProfile: previous,
    });

    expect(result.document.mbti.type).toBe('ISTJ');
    expect(result.document.mbti.cognitiveFunctions.map((item) => item.function)).toEqual(
      deriveStackFromType('ISTJ').map((item) => item.function),
    );
    // The letters and positions are kept, the strengths are this round's own measurement.
    expect(strengthsOf(result.document).get('Te')).toBe(5);
    expect(strengthsOf(result.document).get('Si')).toBe(4);
    expect(result.typeSwitch).toMatchObject({ applied: false, from: 'ISTJ', to: 'ESTJ' });
    expect(result.typeSwitch?.reason).toContain('1-point lead');
    // Te outranks Si here, so this proves the retained stack is still a storable document.
    expect(UserPersonalityDocumentSchema.safeParse(result.document).success).toBe(true);
  });

  it('switches the stored type once the new dominant function leads by two points', async () => {
    const previous = istjPreviousProfile();
    const { runtime } = createRuntime({
      bigFive: () => bigFiveOutput(),
      mbti: () => mbtiOutput({ strengths: { ...ISTJ_STRENGTHS, Si: 2, Te: 5 } }),
    });

    const result = await extractorFor(runtime).structuredCall({
      ...options,
      previousProfile: previous,
    });

    expect(result.document.mbti.type).toBe('ESTJ');
    expect(result.document.mbti.cognitiveFunctions.map((item) => item.function)).toEqual(
      deriveStackFromType('ESTJ').map((item) => item.function),
    );
    expect(result.typeSwitch).toMatchObject({ applied: true, from: 'ISTJ', to: 'ESTJ' });
    expect(result.typeSwitch?.reason).toContain('3-point lead');
    expect(UserPersonalityDocumentSchema.safeParse(result.document).success).toBe(true);
  });

  it('derives the type directly when there is no previous revision to compare against', async () => {
    const { runtime } = createRuntime({
      bigFive: () => bigFiveOutput(),
      mbti: () => mbtiOutput({ strengths: { ...ISTJ_STRENGTHS, Si: 4, Te: 5 } }),
    });

    const result = await extractorFor(runtime).structuredCall(options);

    expect(result.document.mbti.type).toBe('ESTJ');
    expect(result.typeSwitch).toBeNull();
  });
});

describe('personality conclusion model', () => {
  const extractorWithWriter = (
    measurementRuntime: ModelRuntime,
    writerRuntime: ModelRuntime,
    writerModel?: string,
  ) =>
    new PersonalityExtractor({
      agent: 'layer-personality',
      // `conclusionModel` / `conclusionModelRuntime` are the memory profile writer's pair; the
      // measurement pair stays on the memory analysis model.
      ...(writerModel ? { conclusionModel: writerModel } : {}),
      conclusionModelRuntime: writerRuntime,
      model: 'analysis-model',
      modelRuntime: measurementRuntime,
    });

  it('sends calls A/B to the analysis model and call C to the profile writer model', async () => {
    const measurement = createRuntime({ bigFive: () => bigFiveOutput(), mbti: () => mbtiOutput() });
    const writer = createRuntime({});

    const result = await extractorWithWriter(
      measurement.runtime,
      writer.runtime,
      'writer-model',
    ).structuredCall(options);

    // Each call is captured with the model it asked for, so the split is observable per call.
    expect(measurement.calls.map((call) => [call.schema?.name, call.model])).toEqual([
      ['personality_big_five', 'analysis-model'],
      ['personality_mbti', 'analysis-model'],
    ]);
    expect(writer.calls.map((call) => [call.schema?.name, call.model])).toEqual([
      ['personality_conclusion', 'writer-model'],
    ]);
    expect(result.document.conclusion).toBe('User is deliberate and systems-oriented.');
  });

  it('keeps the A/B request models when only the profile writer model differs', async () => {
    const run = async (writerModel?: string) => {
      const measurement = createRuntime({
        bigFive: () => bigFiveOutput(),
        mbti: () => mbtiOutput(),
      });
      const writer = createRuntime({});

      await extractorWithWriter(measurement.runtime, writer.runtime, writerModel).structuredCall(
        options,
      );

      return {
        conclusion: writer.calls.map((call) => call.model),
        measurement: measurement.calls.map((call) => call.model),
      };
    };

    // Same writer model as the analysis model, then a different one.
    const same = await run(undefined);
    const different = await run('writer-model');

    expect(same.measurement).toEqual(['analysis-model', 'analysis-model']);
    expect(different.measurement).toEqual(same.measurement);
    // Without a separate writer model, call C keeps the analysis model (backward compatible).
    expect(same.conclusion).toEqual(['analysis-model']);
    expect(different.conclusion).toEqual(['writer-model']);
  });
});
