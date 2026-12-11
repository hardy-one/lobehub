import type { ModelRuntime } from '@lobechat/model-runtime';
import {
  PERSONALITY_BIG_FIVE_FACETS,
  type PersonalityBigFiveFacet,
  type PersonalityDimensionKey,
  type PersonalityDimensionTrend,
  type PersonalityFacetTrend,
  type UserPersonalityDocument,
} from '@lobechat/types';
import { vi } from 'vitest';

import { personalityDocumentFixture } from '../../../types/src/userMemory/__tests__/personality.fixture';
import { computeDerivedValues } from '../schemas/personality';
import { PersonalityExtractor, type PersonalityV3ExtractorOptions } from './personality';

export const capturedAt = '2026-12-06T09:00:00.000Z';
export const sourceIds = ['source_round_current'];
export const messageIds = ['msg_round_current'];
export const previousMessageId = 'msg_previous_round';
export const previousSourceId = 'source_previous_round';
export const material =
  '<recent_messages id="msg_round_current">I plan each release in small steps and double-check every number before I ship.</recent_messages>';

export const options: PersonalityV3ExtractorOptions = {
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
export const DIMENSION_LEANS: Record<PersonalityDimensionKey, string> = {
  EI: 'I',
  SN: 'N',
  TF: 'T',
  JP: 'J',
};

export const ESTJ_LEANS: Record<PersonalityDimensionKey, string> = {
  EI: 'E',
  SN: 'S',
  TF: 'T',
  JP: 'J',
};

/** Every pole flips from the INTJ fixture to ESFP. */
export const ESFP_LEANS: Record<PersonalityDimensionKey, string> = {
  EI: 'E',
  SN: 'S',
  TF: 'F',
  JP: 'P',
};

export const evidence = (trait: string) => ({
  capturedAt,
  messageId: messageIds[0],
  quote: `User checked ${trait} before shipping.`,
  rationale: `User says they checked ${trait} before shipping, which supports ${trait}.`,
  sourceId: sourceIds[0],
});

export const bigFiveOutput = (
  args: {
    /** Cite a specific utterance instead of this round's own test message. */
    cite?: (facet: PersonalityBigFiveFacet) => undefined | { messageId: string; sourceId: string };
    evidence?: 'empty' | 'foreign' | 'valid';
    rationale?: (facet: PersonalityBigFiveFacet) => string;
    score?: (facet: PersonalityBigFiveFacet) => number;
    trend?: (facet: PersonalityBigFiveFacet) => PersonalityFacetTrend;
  } = {},
) => ({
  facets: PERSONALITY_BIG_FIVE_FACETS.map((facet) => {
    const mode = args.evidence ?? 'valid';
    const base = evidence(`facet ${facet}`);
    const cited = args.cite?.(facet);
    const item = {
      ...base,
      ...cited,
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
      // A facet with nothing to quote makes no claim at all, so the helper never pairs an empty
      // evidence list with `higher` / `lower`; a test that needs that combination builds it itself.
      trend: mode === 'empty' ? 'same' : (args.trend?.(facet) ?? 'higher'),
    };
  }),
});

export const dimensionsOutput = (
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

export const previousProfile = (): UserPersonalityDocument => {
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

/** The score `previousProfile()` stores for one facet, so a round can repeat or move it. */
export const previousFacetScore = (
  document: UserPersonalityDocument,
  facet: PersonalityBigFiveFacet,
) => document.bigFive.facets.find((item) => item.facet === facet)!.score;

/** The domain a document's own facet scores derive, so a comparison is not fixture arithmetic. */
export const derivedDomain = (document: UserPersonalityDocument, domain: string) =>
  computeDerivedValues(document.bigFive.facets).domains.find((item) => item.domain === domain)!;

/**
 * A round whose window still contains the utterance the previous revision already quoted: this is
 * the shape a re-run over overlapping material arrives in, and the one that used to drift scores.
 */
export const rereadOptions: PersonalityV3ExtractorOptions = {
  ...options,
  messageIds: [...messageIds, previousMessageId],
  sourceIds: [...sourceIds, previousSourceId],
};

export interface RuntimePlan {
  bigFive?: () => unknown;
  conclusion?: Array<() => unknown>;
  mbti?: () => unknown;
}

export const createRuntime = (plan: RuntimePlan) => {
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

export const extractorFor = (runtime: ModelRuntime) =>
  new PersonalityExtractor({
    agent: 'layer-personality',
    model: 'gpt-mock',
    modelRuntime: runtime,
  });

export const userContent = (call: { messages: Array<{ content: string; role: string }> }) =>
  call.messages
    .filter((message) => message.role === 'user')
    .map((message) => message.content)
    .join('\n');

export const allContent = (call: { messages: Array<{ content: string; role: string }> }) =>
  call.messages.map((message) => message.content).join('\n');
