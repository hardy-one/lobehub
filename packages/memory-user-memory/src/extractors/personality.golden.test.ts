import type { ModelRuntime } from '@lobechat/model-runtime';
import {
  PERSONALITY_BIG_FIVE_FACETS,
  type PersonalityBigFiveFacet,
  type PersonalityDimensionKey,
  type PersonalityDimensionTrend,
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

/** One round's four judgements, assembled in code into `INTJ`. */
const DIMENSION_LEANS: Record<PersonalityDimensionKey, string> = {
  EI: 'I',
  SN: 'N',
  TF: 'T',
  JP: 'J',
};

const ESTJ_LEANS: Record<PersonalityDimensionKey, string> = {
  EI: 'E',
  SN: 'S',
  TF: 'T',
  JP: 'J',
};

/** Every pole flips from the INTJ fixture to ESFP. */
const ESFP_LEANS: Record<PersonalityDimensionKey, string> = {
  EI: 'E',
  SN: 'S',
  TF: 'F',
  JP: 'P',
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

const dimensionsOutput = (
  args: {
    evidence?: 'empty' | 'foreign' | 'valid';
    leans?: Record<PersonalityDimensionKey, string>;
    /** Message id every quotation cites, so two rounds can cite genuinely different material. */
    messageId?: string;
    trend?: PersonalityDimensionTrend;
  } = {},
) => ({
  dimensions: (['EI', 'SN', 'TF', 'JP'] as const).map((dimension) => {
    const mode = args.evidence ?? 'valid';
    const item = evidence(`dimension ${dimension}`);
    const lean = (args.leans ?? DIMENSION_LEANS)[dimension];

    return {
      clarity: 'clear',
      dimension,
      evidence:
        mode === 'empty'
          ? []
          : [
              mode === 'foreign'
                ? { ...item, messageId: 'msg_from_another_round' }
                : { ...item, messageId: args.messageId ?? item.messageId },
            ],
      lean,
      trend: args.trend ?? 'new',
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
  document.mbti.dimensions = document.mbti.dimensions.map((judgement) => ({
    ...judgement,
    evidence: [
      {
        ...judgement.evidence[0],
        messageIds: [previousMessageId],
        quote: `previous quote for ${judgement.dimension}`,
        rationale: `User says the previous quote for ${judgement.dimension} describes a stable pattern.`,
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

    if (name === 'personality_big_five' || name === 'personality_dimensions') {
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
    expect(personalityPrompt).toContain('Call B — MBTI dimension judgement');
    expect(personalityPrompt).toContain('Never output any of those aggregate values');
    // Call B states a trend per dimension, and the prompt names all four values plus the rule that
    // one utterance may never confirm a dimension twice.
    for (const trend of ['`same`', '`stronger`', '`weaker`', '`new`']) {
      expect(personalityPrompt).toContain(trend);
    }
    expect(personalityPrompt).toContain('`trend` must be `same` when `lean` is `undetermined`');
    expect(personalityPrompt).toContain('The same utterance can never be counted twice');
    expect(personalityPrompt).toContain(
      'Requires at least one quotation that was NOT already quoted',
    );
    expect(buildPersonalityMbtiPrompt(null)).toContain('`stronger` / `weaker` / `same` / `new`');
    expect(personalityPrompt).toContain('NEVER invent');
    expect(personalityPrompt).toContain('Only User’s own genuine conversation utterances');
    expect(personalityPrompt).toContain(
      'Begin every rationale with the exact token phrase `User says `',
    );
    expect(personalityConclusionPrompt).toContain('Do NOT restate specific numbers');
    expect(personalityConclusionPrompt).toContain(
      'An `X` in the four-letter `type` means that dimension is still undetermined',
    );
    expect(personalityConclusionPrompt).toContain(
      'Do not write behavioural conclusions about an `X` dimension',
    );
    expect(personalityConclusionPrompt).toContain(
      'Base conclusions only on the dimensions that are determined',
    );
    expect(
      buildPersonalityConclusionPrompt({
        bigFive: { aspects: [], domains: [], facets: [] },
        mbti: { dimensions: [], type: 'ISXJ' },
      }),
    ).toContain('Treat any `X` in the four-letter `type` as undetermined');
    expect(personalityConclusionPrompt).not.toContain('200 tokens');
    expect(
      buildPersonalityConclusionPrompt({
        bigFive: { aspects: [], domains: [], facets: [] },
        mbti: { dimensions: [], type: 'INTJ' },
      }),
    ).toContain('Write three to five sentences (at most 300 words)');
    // Call C never gained a trend: it writes prose from the merged measurement.
    expect(personalityConclusionPrompt).not.toContain('trend');
    expect(
      buildPersonalityConclusionPrompt({
        bigFive: { aspects: [], domains: [], facets: [] },
        mbti: {
          dimensions: [{ clarity: 'clear', dimension: 'EI', evidence: [], lean: 'I' }],
          type: 'IXXX',
        },
      }),
    ).not.toContain('trend');
    expect(personalityConclusionPrompt).not.toContain('{{ recentMessages }}');
    expect(personalityConclusionPrompt).not.toContain('{{ retrievedContext }}');
  });
});

describe('personality extraction v3', () => {
  it('reads old metadata without carriedOver or pending and treats them as empty', async () => {
    const { runtime } = createRuntime({
      bigFive: () => bigFiveOutput(),
      mbti: () => dimensionsOutput(),
    });
    const extractor = extractorFor(runtime);
    const oldMetadata = {
      model: 'legacy-model',
      promptVersion: 'personality-extraction',
      sources: { bigFive: 'fresh', mbti: 'fresh' },
    };

    // The service passes `metadata.pending` as `previousPending`; rows written before the
    // dimension contract have neither `pending` nor `carriedOver`. Missing fields must not throw.
    const result = await extractor.structuredCall({
      ...options,
      previousProfile: null,
      previousPending: (oldMetadata as Record<string, unknown>).pending as any,
    });

    expect(result.pending).toEqual({});
    expect(result.carriedOver).toEqual({
      'no-evidence': [],
      'unattributed-evidence': [],
    });
    expect(result.document.mbti.type).toBe('INTJ');
  });

  it('runs calls A and B in parallel and writes call C from the merged measurement only', async () => {
    const { runtime, calls, maxInFlight } = createRuntime({
      bigFive: () => bigFiveOutput(),
      mbti: () => dimensionsOutput(),
    });
    const extractor = extractorFor(runtime);

    const result = await extractor.structuredCall(options);

    expect(calls.map((call) => call.schema?.name)).toEqual([
      'personality_big_five',
      'personality_dimensions',
      'personality_conclusion',
    ]);
    // The strict schema sent to the model requires a trend on every dimension.
    expect(JSON.stringify(calls[1].schema)).toContain('"trend"');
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
      mbti: () => dimensionsOutput(),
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

  it('derives aspects, domains and levels in code and assembles the type from dimensions', async () => {
    const { runtime } = createRuntime({
      bigFive: () => bigFiveOutput({ score: () => 30 }),
      mbti: () => dimensionsOutput(),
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
    expect(result.document.mbti.dimensions.map((item) => item.lean)).toEqual(['I', 'N', 'T', 'J']);
    expect(result.document.mbti.type).toBe('INTJ');
  });

  it('keeps the accumulated strength in the stored document', async () => {
    const previous = previousProfile();
    previous.mbti.dimensions = previous.mbti.dimensions.map((item) =>
      item.dimension === 'EI'
        ? { ...item, clarity: 'clear', clearRounds: 2, lean: 'I', strength: 'stable' }
        : item,
    );

    const { runtime } = createRuntime({
      bigFive: () => bigFiveOutput(),
      mbti: () => dimensionsOutput(),
    });
    const result = await extractorFor(runtime).structuredCall({
      ...options,
      previousProfile: previous,
    });

    const ei = result.document.mbti.dimensions.find((item) => item.dimension === 'EI');

    // Regression: the resolved dimensions used to be rebuilt without the v3 fields, so a stable
    // judgement came back as a fresh tentative one and the accumulation never reached storage.
    expect(ei?.strength).toBe('stable');
    expect(ei?.clearRounds).toBe(3);
  });

  it('feeds only previous scores and evidence, never ids or derived values', async () => {
    const previous = previousProfile();
    const { runtime, calls } = createRuntime({
      bigFive: () => bigFiveOutput(),
      mbti: () => dimensionsOutput(),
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
    expect(Object.keys(previousMbti.dimensions[0] ?? {})).toEqual([
      'clarity',
      'clearRounds',
      'dimension',
      'evidence',
      'lean',
      'strength',
    ]);
    expect(buildPersonalityBigFivePrompt(previous)).toContain('PREVIOUS ROUND BIG FIVE');
    expect(buildPersonalityMbtiPrompt(previous)).toContain('PREVIOUS ROUND MBTI DIMENSIONS');
  });

  it('aborts when A succeeds, B fails and there is no previous profile', async () => {
    const { runtime, calls } = createRuntime({
      bigFive: () => bigFiveOutput(),
      mbti: () => dimensionsOutput({ evidence: 'empty' }),
    });
    const extractor = extractorFor(runtime);

    await expect(extractor.structuredCall(options)).rejects.toThrow(/aborted/i);
    expect(calls.some((call) => call.schema?.name === 'personality_conclusion')).toBe(false);
  });

  it.each([
    [
      'a missing trend',
      (item: Record<string, unknown>) => {
        const { trend: _trend, ...withoutTrend } = item;
        return withoutTrend;
      },
    ],
    ['an unknown trend', (item: Record<string, unknown>) => ({ ...item, trend: 'meh' })],
    [
      'stronger without a quotation',
      (item: Record<string, unknown>) => ({
        ...item,
        evidence: [],
        trend: 'stronger',
      }),
    ],
  ])('rejects %s and carries the previous MBTI half over', async (_label, corrupt) => {
    const previous = previousProfile();
    const { runtime } = createRuntime({
      bigFive: () => bigFiveOutput({ score: () => 70 }),
      mbti: () => ({
        dimensions: dimensionsOutput({ trend: 'stronger' }).dimensions.map((item) =>
          corrupt(item as unknown as Record<string, unknown>),
        ),
      }),
    });

    const result = await extractorFor(runtime).structuredCall({
      ...options,
      previousProfile: previous,
    });

    // The whole Call B measurement is rejected, so the previous judgements are carried over
    // instead of the round silently dropping the trend field.
    expect(result.sources).toEqual({ bigFive: 'fresh', mbti: 'carried-over' });
    expect(result.document.mbti.type).toBe(previous.mbti.type);
    expect(result.document.mbti.dimensions.map((item) => item.lean)).toEqual(
      previous.mbti.dimensions.map((item) => item.lean),
    );
    expect(result.reasoning).toContain('MBTI measurement rejected');
    expect(result.reasoning).toContain('trend');
  });

  it('carries over only the failed Big Five path and keeps the fresh MBTI result', async () => {
    const previous = previousProfile();
    const { runtime } = createRuntime({
      bigFive: () => bigFiveOutput({ evidence: 'empty' }),
      mbti: () => dimensionsOutput({ leans: ESTJ_LEANS }),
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
    // A first clear report of E/S is held until a second consecutive round, so the stored
    // letters survive although this round's judgements differ.
    expect(result.document.mbti.type).toBe('INTJ');
    expect(result.pending).toEqual({ EI: { lean: 'E', rounds: 1 }, SN: { lean: 'S', rounds: 1 } });
  });

  it('carries over only the failed MBTI path and keeps the fresh Big Five result', async () => {
    const previous = previousProfile();
    const { runtime } = createRuntime({
      bigFive: () => bigFiveOutput({ score: () => 70 }),
      mbti: () => dimensionsOutput({ evidence: 'empty' }),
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
    expect(result.document.mbti.dimensions.map((item) => item.lean)).toEqual(
      previous.mbti.dimensions.map((item) => item.lean),
    );
  });

  it('carries MBTI from the four-letter type when a legacy previous document has no dimensions', async () => {
    const previous = previousProfile();
    const legacy = structuredClone(previous) as UserPersonalityDocument & {
      mbti: { dimensions?: unknown; cognitiveFunctions?: unknown };
    };
    // A document written before the dimension contract has only `type` and `cognitiveFunctions`.
    delete legacy.mbti.dimensions;
    legacy.mbti.cognitiveFunctions = [
      {
        evidence: previous.bigFive.facets[0].evidence.map((item) => ({
          ...item,
          traitRef: 'mbti.cognitiveFunctions.Ni',
        })),
      },
    ];

    const { runtime } = createRuntime({
      bigFive: () => bigFiveOutput({ score: () => 70 }),
      mbti: () => dimensionsOutput({ evidence: 'empty' }),
    });

    const result = await extractorFor(runtime).structuredCall({
      ...options,
      previousProfile: legacy as UserPersonalityDocument,
    });

    expect(result.sources).toEqual({ bigFive: 'fresh', mbti: 'carried-over' });
    expect(result.document.mbti.type).toBe('INTJ');
    expect(result.document.mbti.dimensions.map((item) => item.lean)).toEqual(['I', 'N', 'T', 'J']);
    expect(result.document.mbti.dimensions.every((item) => item.clarity === 'weak')).toBe(true);
  });

  it('aborts when both measurement paths fail even with a previous profile', async () => {
    const { runtime, calls } = createRuntime({
      bigFive: () => bigFiveOutput({ evidence: 'empty' }),
      mbti: () => dimensionsOutput({ evidence: 'empty' }),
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
      mbti: () => dimensionsOutput(),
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
      mbti: () => dimensionsOutput(),
    });
    const extractor = extractorFor(runtime);

    const result = await extractor.structuredCall(options);

    const quotes = [
      ...result.document.bigFive.facets.flatMap((facet) =>
        facet.evidence.map((item) => item.quote),
      ),
      ...result.document.mbti.dimensions.flatMap((judgement) =>
        judgement.evidence.map((item) => item.quote),
      ),
    ];
    expect(quotes).not.toContain(assistantQuote);
    expect(result.document.bigFive.facets[0]?.evidence).toEqual([]);
    expect(result.document.bigFive.facets[0]?.confidence).toBeLessThanOrEqual(0.2);
    expect(calls).toHaveLength(3);
  });

  it('carries over the previous score when attribution removes a facet’s only quotation', async () => {
    const previous = previousProfile();
    const { runtime } = createRuntime({
      bigFive: () => {
        const output = bigFiveOutput();
        output.facets[0]!.evidence = [
          {
            ...output.facets[0]!.evidence[0]!,
            rationale: 'Assistant says the checking habit was shown in the reply.',
          },
        ];
        output.facets[0]!.score = 91;
        return output;
      },
      mbti: () => dimensionsOutput(),
    });

    const result = await extractorFor(runtime).structuredCall({
      ...options,
      previousProfile: previous,
    });

    const stored = result.document.bigFive.facets.find((facet) => facet.facet === 'O1');
    const inherited = previous.bigFive.facets.find((facet) => facet.facet === 'O1');

    expect(stored?.score).toBe(inherited?.score);
    expect(stored?.score).not.toBe(91);
    expect(stored?.evidence[0]?.quote).toBe('previous quote for O1');
    expect(result.carriedOver).toEqual({
      'no-evidence': [],
      'unattributed-evidence': ['O1'],
    });
  });

  it('floors an unattributed facet at 50 when there is no previous revision', async () => {
    const { runtime } = createRuntime({
      bigFive: () => {
        const output = bigFiveOutput();
        output.facets[0]!.evidence = [
          {
            ...output.facets[0]!.evidence[0]!,
            rationale: 'Assistant says the checking habit was shown in the reply.',
          },
        ];
        output.facets[0]!.score = 91;
        return output;
      },
      mbti: () => dimensionsOutput(),
    });

    const result = await extractorFor(runtime).structuredCall(options);

    expect(result.document.bigFive.facets[0]?.score).toBe(50);
    expect(result.carriedOver).toEqual({
      'no-evidence': [],
      'unattributed-evidence': ['O1'],
    });
    expect(result.unmeasured.facets).toEqual([]);
  });

  it('falls back to the previous revision when a fresh path loses all attributed evidence', async () => {
    const previous = previousProfile();
    const { runtime, calls } = createRuntime({
      bigFive: () =>
        bigFiveOutput({
          rationale: () => 'Assistant says the checking habit was shown in the reply.',
        }),
      mbti: () => dimensionsOutput(),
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

  it('records post-attribution facet carry-over in the extracted metadata', async () => {
    const previous = previousProfile();
    const { runtime, calls } = createRuntime({
      bigFive: () => {
        const output = bigFiveOutput();
        output.facets[0]!.evidence = [
          {
            ...output.facets[0]!.evidence[0]!,
            rationale: 'Assistant says the checking habit was shown in the reply.',
          },
        ];
        return output;
      },
      mbti: () => dimensionsOutput(),
    });

    const result = await extractorFor(runtime).structuredCall({
      ...options,
      previousProfile: previous,
    });

    expect(result.carriedOver).toMatchObject({
      'no-evidence': [],
      'unattributed-evidence': ['O1'],
    });
    expect(result.reasoning).toContain('attribution removed all their evidence');
    expect(calls).toHaveLength(3);
  });

  it('aborts when a fresh path loses all attributed evidence and no previous revision exists', async () => {
    const { runtime, calls } = createRuntime({
      bigFive: () =>
        bigFiveOutput({
          rationale: () => 'Assistant says the checking habit was shown in the reply.',
        }),
      mbti: () => dimensionsOutput(),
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
      mbti: () => dimensionsOutput(),
    });
    const extractor = extractorFor(runtime);

    const result = await extractor.structuredCall(options);

    expect(calls).toHaveLength(3);
    expect(result.document.conclusion).toBe(longConclusion);
  });
});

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
      mbti: () => dimensionsOutput(),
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
    expect(result.carriedOver).toEqual({
      'no-evidence': ['O1'],
      'unattributed-evidence': [],
    });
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
      mbti: () => dimensionsOutput(),
    });

    const result = await extractorFor(runtime).structuredCall(options);

    expect(result.document.bigFive.facets[0]?.score).toBe(50);
    expect(result.carriedOver).toEqual({
      'no-evidence': [],
      'unattributed-evidence': [],
    });
    expect(result.unmeasured.facets).toEqual(['O1']);
  });

  it('holds a differing letter for one clear round and switches on the second', async () => {
    const previous = previousProfile(); // INTJ
    let mbtiRound = 0;
    const { runtime, calls } = createRuntime({
      bigFive: () => bigFiveOutput(),
      mbti: () =>
        dimensionsOutput({
          leans: ESTJ_LEANS,
          messageId: mbtiRound++ === 0 ? 'msg_round_current' : 'msg_round_next',
        }),
    });
    const extractor = extractorFor(runtime);

    const held = await extractor.structuredCall({
      ...options,
      previousProfile: previous,
    });
    expect(held.document.mbti.type).toBe('INTJ');
    expect(held.pending).toEqual({ EI: { lean: 'E', rounds: 1 }, SN: { lean: 'S', rounds: 1 } });
    expect(held.typeSwitch).toBeNull();

    // The second round has to bring its own new quotation: repeating the first round's quote is
    // not a second confirmation and cannot complete the pending candidate.
    const secondRoundMaterial = ['msg_round_current', 'msg_round_next'];
    const switched = await extractor.structuredCall({
      ...options,
      messageIds: secondRoundMaterial,
      previousConfirmation: held.confirmation,
      previousPending: held.pending,
      previousProfile: held.document,
    });
    expect(switched.document.mbti.type).toBe('ESTJ');
    expect(switched.typeSwitch).toMatchObject({
      applied: true,
      dimension: 'EI',
      from: 'I',
      to: 'E',
    });
    expect(UserPersonalityDocumentSchema.safeParse(switched.document).success).toBe(true);
    expect(calls).toHaveLength(6);
  });

  it('advances a four-dimension INTJ → ESFP flip through pending across two rounds', async () => {
    const previous = previousProfile(); // INTJ
    let mbtiRound = 0;
    const { runtime } = createRuntime({
      bigFive: () => bigFiveOutput(),
      mbti: () =>
        dimensionsOutput({
          leans: ESFP_LEANS,
          messageId: mbtiRound++ === 0 ? 'msg_round_current' : 'msg_round_next',
        }),
    });
    const extractor = extractorFor(runtime);

    const held = await extractor.structuredCall({ ...options, previousProfile: previous });

    // The first clear round records every flipped pole as a pending candidate. The evidence
    // behind those judgements must survive attribution even though the stored letters stay INTJ.
    expect(held.document.mbti.type).toBe('INTJ');
    expect(held.pending).toEqual({
      EI: { lean: 'E', rounds: 1 },
      SN: { lean: 'S', rounds: 1 },
      TF: { lean: 'F', rounds: 1 },
      JP: { lean: 'P', rounds: 1 },
    });

    const switched = await extractor.structuredCall({
      ...options,
      messageIds: ['msg_round_current', 'msg_round_next'],
      previousConfirmation: held.confirmation,
      previousPending: held.pending,
      previousProfile: held.document,
    });

    expect(switched.document.mbti.type).toBe('ESFP');
    expect(switched.typeSwitch).toMatchObject({
      applied: true,
      dimension: 'EI',
      from: 'I',
      to: 'E',
    });
  });

  it('marks a revision with three undetermined dimensions', async () => {
    const { runtime } = createRuntime({
      bigFive: () => bigFiveOutput(),
      mbti: () => ({
        dimensions: dimensionsOutput().dimensions.map((item, index) =>
          index === 0
            ? item
            : {
                ...item,
                clarity: 'undetermined',
                evidence: [],
                lean: 'undetermined',
                trend: 'same',
              },
        ),
      }),
    });

    const result = await extractorFor(runtime).structuredCall({
      ...options,
      previousProfile: null,
    });
    expect(result.insufficientDimensions).toBe(true);
    expect(result.document.mbti.type).toBe('IXXX');
    expect(UserPersonalityDocumentSchema.safeParse(result.document).success).toBe(true);
  });

  it('aborts when every dimension is undetermined', async () => {
    const { runtime, calls } = createRuntime({
      bigFive: () => bigFiveOutput(),
      mbti: () => ({
        dimensions: dimensionsOutput().dimensions.map((item) => ({
          ...item,
          clarity: 'undetermined',
          evidence: [],
          lean: 'undetermined',
          trend: 'same',
        })),
      }),
    });

    await expect(extractorFor(runtime).structuredCall(options)).rejects.toThrow(/aborted/i);
    expect(calls.some((call) => call.schema?.name === 'personality_conclusion')).toBe(false);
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
    const measurement = createRuntime({
      bigFive: () => bigFiveOutput(),
      mbti: () => dimensionsOutput(),
    });
    const writer = createRuntime({});

    const result = await extractorWithWriter(
      measurement.runtime,
      writer.runtime,
      'writer-model',
    ).structuredCall(options);

    // Each call is captured with the model it asked for, so the split is observable per call.
    expect(measurement.calls.map((call) => [call.schema?.name, call.model])).toEqual([
      ['personality_big_five', 'analysis-model'],
      ['personality_dimensions', 'analysis-model'],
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
        mbti: () => dimensionsOutput(),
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
