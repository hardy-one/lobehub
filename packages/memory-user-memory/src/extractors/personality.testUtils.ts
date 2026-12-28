import type { ChatCompletionTool, ModelRuntime } from '@lobechat/model-runtime';
import type {
  PersonalityDimensionKey,
  PersonalityDimensionTrend,
  PersonalityIndicatorCode,
  UserPersonalityDocument,
} from '@lobechat/types';
import { vi } from 'vitest';

import { personalityDocumentFixture } from '../../../types/src/userMemory/__tests__/personality.fixture';
import { PERSONALITY_INDICATOR_IDS } from '../personality/indicators';
import {
  formatPersonalityWindowMaterial,
  type PersonalityMaterialMessage,
} from '../personality/windows';
import {
  type PersonalityExtractionMaterial,
  PersonalityExtractor,
  type PersonalityExtractorConfig,
  type PersonalityV3ExtractorOptions,
} from './personality';

export const capturedAt = '2026-12-06T09:00:00.000Z';
export const sourceIds = ['source_round_current'];
export const messageIds = ['msg_round_current'];
export const previousMessageId = 'msg_previous_round';
export const previousSourceId = 'source_previous_round';

/** The utterance this round's window holds; every default quotation below is a slice of it. */
export const windowText =
  'I write down what counts as done before I start, and I add a test even after the feature passed review.';

export const windowMessage: PersonalityMaterialMessage = {
  content: windowText,
  createdAt: new Date('2026-12-06T08:00:00.000Z'),
  id: messageIds[0] as string,
  role: 'user',
  sourceId: sourceIds[0] as string,
};

/** The rendered block a call receives; the structured messages below are what a quotation checks against. */
export const material = formatPersonalityWindowMaterial([windowMessage]);

/** One round's material, in the shape the service hands the extractor. */
export const roundMaterial: PersonalityExtractionMaterial = {
  capturedAt: new Date(capturedAt),
  language: 'English',
  messageIds,
  messages: [windowMessage],
  recentMessages: material,
  retrievedContexts: [
    '<user_memories><user_memories_activity>I keep a checklist.</user_memories_activity></user_memories>',
  ],
  retrievedIdentitiesContext: '<user_memories_identities />',
  sourceIds,
};

export const options: PersonalityV3ExtractorOptions = { material: roundMaterial };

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

export interface IndicatorsOutputArgs {
  /** Code per indicator; the default is `n/a`, which is the cheapest honest answer. */
  code?: (indicatorId: string) => PersonalityIndicatorCode;
  /** Omit indicators from the answer, so a window can be partial. */
  omit?: string[];
  /** Override the citation of a judgement; the default `hit` cites `windowText` verbatim. */
  quote?: (
    indicatorId: string,
  ) => undefined | { messageId?: string; quote?: string; sourceId?: string };
}

/**
 * A Call A answer covering the whole indicator set once. A `hit` cites the window message verbatim
 * because the ledger machine-checks it; a test that needs an unlocatable quotation overrides it.
 */
export const indicatorsOutput = (args: IndicatorsOutputArgs = {}) => ({
  judgements: PERSONALITY_INDICATOR_IDS.filter(
    (indicatorId) => !args.omit?.includes(indicatorId),
  ).map((indicatorId) => {
    const code = args.code?.(indicatorId) ?? 'n/a';
    const cited =
      args.quote?.(indicatorId) ??
      (code === 'hit' ? { messageId: messageIds[0], quote: windowText } : undefined);

    return {
      code,
      indicatorId,
      rationale: `judgement for ${indicatorId}`,
      ...cited,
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

/** A stored document written under the retired facet-score contract. */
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

export interface RuntimePlan {
  conclusion?: Array<() => unknown>;
  indicators?: () => unknown;
  mbti?: () => unknown;
}

export interface RuntimeCall {
  messages: Array<{ content: string; role: string }>;
  metadata?: Record<string, unknown>;
  model?: string;
  name?: string;
  schema?: { name?: string; strict?: boolean };
  tools?: ChatCompletionTool[];
}

export const createRuntime = (plan: RuntimePlan) => {
  const calls: RuntimeCall[] = [];
  let conclusionIndex = 0;
  let inFlight = 0;
  let maxInFlight = 0;

  const generateObject = vi.fn(
    async (payload: RuntimeCall, context?: { metadata?: Record<string, unknown> }) => {
      const name = payload.tools?.[0]?.function.name ?? payload.schema?.name;
      calls.push({ ...payload, metadata: context?.metadata, name });

      const asRuntimeResult = (value: unknown) =>
        payload.tools ? [{ arguments: value, name }] : value;

      if (name === 'personality_indicators' || name === 'personality_dimensions') {
        inFlight += 1;
        maxInFlight = Math.max(maxInFlight, inFlight);
        try {
          const handler = name === 'personality_indicators' ? plan.indicators : plan.mbti;
          if (!handler) throw new Error(`No ${name} handler in this test.`);
          return asRuntimeResult(await handler());
        } finally {
          inFlight -= 1;
        }
      }

      if (name === 'personality_conclusion') {
        const handler = plan.conclusion?.[conclusionIndex++];
        return asRuntimeResult(
          handler ? await handler() : { conclusion: 'User is deliberate and systems-oriented.' },
        );
      }

      throw new Error(`Unexpected schema ${String(name)}.`);
    },
  );

  return {
    calls,
    runtime: { generateObject } as unknown as ModelRuntime,
    maxInFlight: () => maxInFlight,
  };
};

export const extractorFor = (
  runtime: ModelRuntime,
  config: Partial<
    Pick<PersonalityExtractorConfig, 'conclusionRecovery' | 'indicatorWindowRecovery'>
  > = {},
) =>
  new PersonalityExtractor({
    agent: 'layer-personality',
    model: 'gpt-mock',
    modelRuntime: runtime,
    ...config,
  });

export const userContent = (call: { messages: Array<{ content: string; role: string }> }) =>
  call.messages
    .filter((message) => message.role === 'user')
    .map((message) => message.content)
    .join('\n');

export const allContent = (call: { messages: Array<{ content: string; role: string }> }) =>
  call.messages.map((message) => message.content).join('\n');
