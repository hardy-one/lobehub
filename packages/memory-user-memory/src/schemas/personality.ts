import type {
  PersonalityBigFiveAspect,
  PersonalityBigFiveDomain,
  PersonalityBigFiveDomainLevel,
  PersonalityBigFiveFacet,
  PersonalityDimensionJudgement,
  PersonalityDimensionKey,
  PersonalityMbtiType,
  UserPersonalityBigFiveAspectScore,
  UserPersonalityBigFiveDomainScore,
  UserPersonalityDocument,
  UserPersonalityEvidence,
} from '@lobechat/types';
import {
  PERSONALITY_ASPECT_FACETS,
  PERSONALITY_BIG_FIVE_ASPECTS,
  PERSONALITY_BIG_FIVE_DOMAINS,
  PERSONALITY_BIG_FIVE_FACETS,
  PERSONALITY_DIMENSION_CLARITIES,
  PERSONALITY_DIMENSION_KEYS,
  PERSONALITY_DIMENSION_POLES,
  PERSONALITY_DIMENSION_TRENDS,
  PERSONALITY_FACET_DOMAINS,
  PERSONALITY_FACET_TRENDS,
  PERSONALITY_UNDETERMINED_LEAN,
  PERSONALITY_UNKNOWN_MBTI_LETTER,
} from '@lobechat/types';
import { z } from 'zod';

const boundedNumber = (max: number) => z.number().finite().min(0).max(max);

const NonEmptyString = z.string().trim().min(1);

/**
 * Single implementation of the persisted Big Five domain bands.
 * low < 40 ≤ medium < 60 ≤ high.
 */
export const describeDomainLevel = (score: number): PersonalityBigFiveDomainLevel => {
  if (!Number.isFinite(score)) {
    throw new RangeError(`Big Five domain score must be finite, received ${String(score)}.`);
  }
  if (score < 40) return 'low';
  if (score < 60) return 'medium';
  return 'high';
};

/** One model-scored Big Five facet, as calls A reports it. */
export interface PersonalityFacetMeasurement {
  confidence: number;
  facet: PersonalityBigFiveFacet;
  score: number;
}

/** Everything the contract derives in code from the Big Five scores. */
export interface DerivedPersonalityValues {
  aspects: UserPersonalityBigFiveAspectScore[];
  domains: UserPersonalityBigFiveDomainScore[];
}

const arithmeticMean = (values: readonly number[], label: string): number => {
  if (values.length === 0) {
    throw new RangeError(`Cannot average ${label}: the group is empty.`);
  }

  return values.reduce((sum, value) => sum + value, 0) / values.length;
};

const indexFacets = (
  facets: readonly PersonalityFacetMeasurement[],
): Map<PersonalityBigFiveFacet, PersonalityFacetMeasurement> => {
  const byFacet = new Map<PersonalityBigFiveFacet, PersonalityFacetMeasurement>();

  for (const item of facets) {
    if (byFacet.has(item.facet)) {
      throw new RangeError(`Duplicate Big Five facet ${item.facet}.`);
    }
    byFacet.set(item.facet, item);
  }

  const missing = PERSONALITY_BIG_FIVE_FACETS.filter((facet) => !byFacet.has(facet));
  if (missing.length > 0) {
    throw new RangeError(`Missing Big Five facets: ${missing.join(', ')}.`);
  }

  return byFacet;
};

/**
 * Legacy read-side aggregation: derives aspects, domains and their level bands from the 30 stored
 * facet scores of a pre-ledger revision. New revisions store no score, so this runs only for old
 * rows and for the tests that still validate them.
 *
 * The MBTI type is not derived here: it comes from the four per-dimension judgements through
 * `resolveTypeFromDimensions`, which is the only source of a letter.
 */
export const computeDerivedValues = (
  facets: readonly PersonalityFacetMeasurement[],
): DerivedPersonalityValues => {
  const byFacet = indexFacets(facets);
  const groupOf = (facetIds: readonly PersonalityBigFiveFacet[]): PersonalityFacetMeasurement[] =>
    facetIds.map((facet) => {
      const measurement = byFacet.get(facet);
      if (!measurement) throw new RangeError(`Missing Big Five facet ${facet}.`);
      return measurement;
    });

  const aspects = PERSONALITY_BIG_FIVE_ASPECTS.map((aspect) => {
    const group = groupOf(PERSONALITY_ASPECT_FACETS[aspect]);

    return {
      aspect,
      confidence: arithmeticMean(
        group.map((item) => item.confidence),
        `aspect ${aspect} confidence`,
      ),
      score: Math.round(
        arithmeticMean(
          group.map((item) => item.score),
          `aspect ${aspect} score`,
        ),
      ),
    };
  });

  const domains = PERSONALITY_BIG_FIVE_DOMAINS.map((domain) => {
    const group = groupOf(
      PERSONALITY_BIG_FIVE_FACETS.filter((facet) => PERSONALITY_FACET_DOMAINS[facet] === domain),
    );
    const score = Math.round(
      arithmeticMean(
        group.map((item) => item.score),
        `domain ${domain} score`,
      ),
    );

    return {
      confidence: arithmeticMean(
        group.map((item) => item.confidence),
        `domain ${domain} confidence`,
      ),
      domain,
      level: describeDomainLevel(score),
      score,
    };
  });

  return { aspects, domains };
};

const domainLevel = z.enum(['low', 'medium', 'high']);

const traitPath = z
  .string()
  .regex(
    /^(document\.conclusion|mbti\.dimensions\.(?:EI|SN|TF|JP)|bigFive\.facets\.[OCEAN][1-6])$/,
    'traitRef must be a known evidence path such as mbti.dimensions.EI or bigFive.facets.C6',
  );

const evidenceSchema = z.object({
  activityRef: z.string().trim().min(1).optional(),
  capturedAt: z.coerce.date(),
  messageIds: z.array(z.string()),
  quote: NonEmptyString,
  rationale: NonEmptyString,
  sourceIds: z.array(z.string()),
  traitRef: traitPath,
  weight: boundedNumber(1),
}) satisfies z.ZodType<UserPersonalityEvidence>;

/**
 * A rationale that does not attribute the quotation to User cannot prove that a
 * task instruction, system prompt or assistant reply was not mistaken for User's
 * own words. Such evidence is removed without changing the stored evidence type.
 */
const isUserAttributedEvidence = (item: UserPersonalityEvidence): boolean => {
  const rationale = item.rationale;
  const hasUserAttribution =
    /(?:^|[\s"“'([])(?:user|用户)(?:\s+(?:says|said|wrote|states|reports|mentioned|requests?|asks?)|说|表示|提到|写道|要求|:|：|’s|'s)/i.test(
      rationale,
    );
  const namesAgentInstructions =
    /task instruction|system (?:text|prompt)|agent|assistant|handoff|codex|claude/i.test(rationale);
  return hasUserAttribution && !namesAgentInstructions;
};

const bigFiveFacet = z.enum([
  'O1',
  'O2',
  'O3',
  'O4',
  'O5',
  'O6',
  'C1',
  'C2',
  'C3',
  'C4',
  'C5',
  'C6',
  'E1',
  'E2',
  'E3',
  'E4',
  'E5',
  'E6',
  'A1',
  'A2',
  'A3',
  'A4',
  'A5',
  'A6',
  'N1',
  'N2',
  'N3',
  'N4',
  'N5',
  'N6',
]);
const bigFiveAspect = z.enum([
  'O-Intellect',
  'O-OpennessToExperience',
  'C-Orderliness',
  'C-Productivity',
  'E-Assertiveness',
  'E-Enthusiasm',
  'A-Compassion',
  'A-Politeness',
  'N-Emotionality',
  'N-Withdrawal',
]);

const exactKeySet = <T extends string>(
  expected: readonly T[],
  label: string,
  values: T[],
  ctx: z.RefinementCtx,
) => {
  const counts = new Map<T, number>();
  for (const value of values) counts.set(value, (counts.get(value) ?? 0) + 1);

  const duplicates = [...counts].filter(([, count]) => count > 1).map(([value]) => value);
  const missing = expected.filter((value) => !counts.has(value));
  if (duplicates.length === 0 && missing.length === 0) return;

  const details = [
    duplicates.length > 0 ? `duplicate: ${duplicates.join(', ')}` : '',
    missing.length > 0 ? `missing: ${missing.join(', ')}` : '',
  ]
    .filter(Boolean)
    .join('; ');
  ctx.addIssue({
    code: 'custom',
    message: `${label} must contain each of the ${expected.length} values exactly once; ${details}`,
  });
};

interface StoredMbtiInput {
  dimensions: Array<{
    clarity: string;
    dimension: PersonalityDimensionKey;
    lean: string;
  }>;
  type: string;
}

const dimensionLetter = (judgement: { lean: string }): string =>
  judgement.lean === PERSONALITY_UNDETERMINED_LEAN
    ? PERSONALITY_UNKNOWN_MBTI_LETTER
    : judgement.lean;

/**
 * A stored document's MBTI part is one claim, not two: every letter of `type` must be the lean
 * `dimensions` reports for that position, `X` where the dimension is undetermined, and a judgement
 * that reports no lean must also say its clarity is `undetermined`.
 */
const validateMbtiDimensions = (mbti: StoredMbtiInput, ctx: z.RefinementCtx) => {
  exactKeySet(
    PERSONALITY_DIMENSION_KEYS,
    'mbti.dimensions.dimension',
    mbti.dimensions.map((item) => item.dimension),
    ctx,
  );

  for (const item of mbti.dimensions) {
    if (item.lean === PERSONALITY_UNDETERMINED_LEAN) {
      if (item.clarity !== 'undetermined') {
        ctx.addIssue({
          code: 'custom',
          message: `Dimension ${item.dimension} reports no lean, so its clarity must be undetermined.`,
          path: ['dimensions'],
        });
      }
      continue;
    }

    if (!PERSONALITY_DIMENSION_POLES[item.dimension].includes(item.lean)) {
      ctx.addIssue({
        code: 'custom',
        message: `Lean ${item.lean} is not a pole of ${item.dimension}: expected ${PERSONALITY_DIMENSION_POLES[
          item.dimension
        ].join(' or ')}, or ${PERSONALITY_UNDETERMINED_LEAN}.`,
        path: ['dimensions'],
      });
    }
  }

  const reported = PERSONALITY_DIMENSION_KEYS.map((dimension) => {
    const judgement = mbti.dimensions.find((item) => item.dimension === dimension);
    return judgement ? dimensionLetter(judgement) : (PERSONALITY_UNKNOWN_MBTI_LETTER as string);
  }).join('');

  if (reported !== mbti.type) {
    ctx.addIssue({
      code: 'custom',
      message: `MBTI type ${mbti.type} does not match the letters the dimensions report (${reported}).`,
      path: ['type'],
    });
  }
};

const stepEvidenceSchema = z.object({
  capturedAt: z.string().datetime().optional(),
  messageId: z.string().optional(),
  quote: NonEmptyString,
  rationale: NonEmptyString,
  sourceId: z.string().optional(),
});

/**
 * Legacy Call A — the retired Big Five facet-scoring contract. It is kept because rows written
 * before the behavioural-evidence ledger still carry these 30 scores and have to be validated and
 * read; the extractor no longer asks the model for it. New revisions write no facet score.
 *
 * Aspects, domains and levels were never requested from the model: `computeDerivedValues` derives
 * them from these 30 scores.
 *
 * Every facet states a `trend` against the previous revision's score for that same facet:
 *
 * - `same` is the trend of a facet that adds nothing, so the previous score, confidence and
 *   evidence stand. A facet that omits `trend` is read the same way.
 * - `higher` / `lower` claim a change and are only honoured with a quotation that supports it. The
 *   check runs per facet after attribution, not here: one facet that cannot argue its change is
 *   carried over on its own and the other 29 scores of the round still apply.
 */
export const bigFiveStepSchema = z.object({
  facets: z
    .array(
      z.object({
        confidence: boundedNumber(1),
        evidence: z.array(stepEvidenceSchema),
        facet: bigFiveFacet,
        score: boundedNumber(100),
        trend: z.enum(PERSONALITY_FACET_TRENDS).optional(),
      }),
    )
    .min(30)
    .superRefine((facets, ctx) => {
      exactKeySet(
        PERSONALITY_BIG_FIVE_FACETS,
        'facets.facet',
        facets.map((item) => item.facet),
        ctx,
      );
    }),
});

/**
 * Whether a four-letter type is well formed while still carrying undetermined dimensions: four
 * letters long, every position one of that position's poles or `X`, and not four `X` (a type with
 * nothing determined is not a type).
 */
export const isPersonalityMbtiTypeWithUnknowns = (type: string): boolean => {
  if (type.length !== PERSONALITY_DIMENSION_KEYS.length) return false;
  if (type === PERSONALITY_UNKNOWN_MBTI_LETTER.repeat(type.length)) return false;

  return PERSONALITY_DIMENSION_KEYS.every((dimension, index) => {
    const letter = type[index];
    if (!letter) return false;

    return (
      letter === PERSONALITY_UNKNOWN_MBTI_LETTER ||
      PERSONALITY_DIMENSION_POLES[dimension].includes(letter)
    );
  });
};

const DIMENSION_LEANS = [
  'E',
  'I',
  'S',
  'N',
  'T',
  'F',
  'J',
  'P',
  PERSONALITY_UNDETERMINED_LEAN,
] as const;

/**
 * Call B (dimensions) — one judgement per dichotomy, each with the evidence behind it and the trend
 * it states against the previous revision. The four-letter type is assembled in code from these
 * leans; the model never writes the type itself, and it never writes a strength either: `trend` is
 * the only thing that may move `clearRounds` / `strength`, and the resolver applies it.
 *
 * The trend contract is enforced here so a round that breaks it fails as a whole and falls back to
 * the previous revision, instead of being silently ignored field by field:
 *
 * - `undetermined` lean → `trend: same` (there is nothing to strengthen or weaken).
 * - `stronger` / `weaker` / `new` → at least one quotation, because a change of strength has to be
 *   argued from material. `same` is the one trend that may arrive with no evidence at all.
 */
export const dimensionsStepSchema = z.object({
  dimensions: z
    .array(
      z.object({
        clarity: z.enum(PERSONALITY_DIMENSION_CLARITIES),
        dimension: z.enum(PERSONALITY_DIMENSION_KEYS),
        evidence: z.array(stepEvidenceSchema),
        lean: z.enum(DIMENSION_LEANS),
        trend: z.enum(PERSONALITY_DIMENSION_TRENDS),
      }),
    )
    .min(4)
    .superRefine((dimensions, ctx) => {
      exactKeySet(
        PERSONALITY_DIMENSION_KEYS,
        'dimensions.dimension',
        dimensions.map((item) => item.dimension),
        ctx,
      );
      for (const item of dimensions) {
        if (item.lean === PERSONALITY_UNDETERMINED_LEAN) {
          if (item.clarity !== 'undetermined') {
            ctx.addIssue({
              code: 'custom',
              message: `Dimension ${item.dimension} reports no lean, so its clarity must be undetermined.`,
            });
          }
          if (item.trend !== 'same') {
            ctx.addIssue({
              code: 'custom',
              message: `Dimension ${item.dimension} reports no lean, so its trend must be same; received ${item.trend}.`,
            });
          }
          continue;
        }
        if (PERSONALITY_DIMENSION_POLES[item.dimension].includes(item.lean)) {
          if (item.trend !== 'same' && item.evidence.length === 0) {
            ctx.addIssue({
              code: 'custom',
              message: `Dimension ${item.dimension} states trend ${item.trend} without a quotation; only same may carry no evidence.`,
            });
          }
          continue;
        }

        ctx.addIssue({
          code: 'custom',
          message: `Lean ${item.lean} is not a pole of ${item.dimension}: expected ${PERSONALITY_DIMENSION_POLES[item.dimension].join(' or ')}, or ${PERSONALITY_UNDETERMINED_LEAN}.`,
        });
      }
    }),
}) satisfies z.ZodType<{ dimensions: PersonalityDimensionJudgement[] }>;

/** Call C — the written conclusion alone; it reads the merged structure, not the conversation. */
export const conclusionStepSchema = z.object({
  conclusion: NonEmptyString,
});

export type BigFiveStep = z.infer<typeof bigFiveStepSchema>;
export type DimensionsStep = z.infer<typeof dimensionsStepSchema>;
export type ConclusionStep = z.infer<typeof conclusionStepSchema>;

/** One stored dimension judgement: the lean and clarity plus the quotations behind them. */
const storedDimensionSchema = z.object({
  clarity: z.enum(PERSONALITY_DIMENSION_CLARITIES),
  clearRounds: z.number().int().min(0).optional(),
  dimension: z.enum(PERSONALITY_DIMENSION_KEYS),
  evidence: z.array(evidenceSchema),
  lastChangedVersion: z.number().int().positive().nullable().optional(),
  lean: z.enum(DIMENSION_LEANS),
  strength: z.enum(['stable', 'tentative', 'weak', 'unknown']).optional(),
});
const documentSchema = z.object({
  documentVersion: z.literal(3).optional(),
  bigFive: z.object({
    aspects: z
      .array(
        z.object({
          aspect: bigFiveAspect,
          confidence: boundedNumber(1),
          score: boundedNumber(100),
        }),
      )
      .min(0)
      .superRefine((aspects, ctx) => {
        // An empty block is a ledger-based revision: it stores judgements, not facet readings.
        if (aspects.length === 0) return;
        exactKeySet(
          PERSONALITY_BIG_FIVE_ASPECTS,
          'aspects.aspect',
          aspects.map((item) => item.aspect),
          ctx,
        );
      }),
    domains: z
      .array(
        z.object({
          confidence: boundedNumber(1),
          domain: z.enum(['O', 'C', 'E', 'A', 'N']),
          level: domainLevel,
          score: boundedNumber(100),
        }),
      )
      .min(0)
      .superRefine((domains, ctx) => {
        // An empty block is a ledger-based revision: it stores judgements, not domain readings.
        if (domains.length === 0) return;
        exactKeySet(
          PERSONALITY_BIG_FIVE_DOMAINS,
          'bigFive.domains.domain',
          domains.map((item) => item.domain),
          ctx,
        );
        for (const item of domains) {
          const expected = describeDomainLevel(item.score);
          if (item.level !== expected) {
            ctx.addIssue({
              code: 'custom',
              message: `Domain ${item.domain} level ${item.level} does not match score ${item.score} (expected ${expected}).`,
            });
          }
        }
      }),
    facets: z
      .array(
        z.object({
          confidence: boundedNumber(1),
          evidence: z.array(evidenceSchema),
          facet: bigFiveFacet,
          score: boundedNumber(100),
        }),
      )
      .min(0)
      .superRefine((facets, ctx) => {
        // An empty block is a ledger-based revision: it stores judgements, not facet readings.
        if (facets.length === 0) return;
        exactKeySet(
          PERSONALITY_BIG_FIVE_FACETS,
          'bigFive.facets.facet',
          facets.map((item) => item.facet),
          ctx,
        );
      }),
  }),
  conclusion: NonEmptyString,
  mbti: z
    .object({
      dimensions: z.array(storedDimensionSchema).min(4),
      type: z
        .string()
        .refine(
          isPersonalityMbtiTypeWithUnknowns,
          'type must be four letters, one per dichotomy, with X where a dimension is undetermined',
        )
        .transform((value): PersonalityMbtiType => value as PersonalityMbtiType),
    })
    .superRefine(validateMbtiDimensions),
}) satisfies z.ZodType<UserPersonalityDocument>;

export interface PersonalityInputIds {
  messageIds: readonly string[];
  sourceIds: readonly string[];
}

const invalidRefs = (evidence: UserPersonalityEvidence, allowed: PersonalityInputIds): string[] => {
  const knownSources = new Set<string>(allowed.sourceIds);
  const knownMessages = new Set<string>(allowed.messageIds);
  return [
    ...evidence.sourceIds
      .filter((id: string) => !knownSources.has(id))
      .map((id: string) => `source:${id}`),
    ...evidence.messageIds
      .filter((id: string) => !knownMessages.has(id))
      .map((id: string) => `message:${id}`),
  ];
};

const allEvidence = (document: UserPersonalityDocument): UserPersonalityEvidence[] => [
  ...document.bigFive.facets.flatMap(
    (facet: UserPersonalityDocument['bigFive']['facets'][number]) => facet.evidence,
  ),
  ...document.mbti.dimensions.flatMap((judgement) => judgement.evidence),
];

const requireUserAttribution = (document: UserPersonalityDocument): UserPersonalityDocument => {
  const attributed = (evidence: UserPersonalityEvidence[]) =>
    evidence.filter(isUserAttributedEvidence);
  const withoutAttribution = allEvidence(document).filter(
    (evidence) => !isUserAttributedEvidence(evidence),
  );

  if (withoutAttribution.length === 0) return document;

  const lowerConfidence = (value: number, evidence: UserPersonalityEvidence[]) =>
    evidence.length === 0 ? Math.min(value, 0.2) : value;

  return {
    ...document,
    bigFive: {
      ...document.bigFive,
      facets: document.bigFive.facets.map((facet) => {
        const evidence = attributed(facet.evidence);
        return { ...facet, confidence: lowerConfidence(facet.confidence, evidence), evidence };
      }),
    },
    mbti: {
      ...document.mbti,
      dimensions: document.mbti.dimensions.map((judgement) => {
        const evidence = attributed(judgement.evidence);
        // Without a quotation supporting it, a lean is no longer a determination. Keep the lean
        // for display, but withdraw the clear signal so the type resolver cannot act on it.
        return {
          ...judgement,
          clarity: evidence.length === 0 ? ('undetermined' as const) : judgement.clarity,
          evidence,
        };
      }),
    },
  };
};

/**
 * Runtime extraction contract. `UserPersonalityDocumentSchema` matches the stored document
 * shape; `parseUserPersonalityDocument` additionally binds every evidence reference to the
 * IDs that were actually supplied in this extraction round.
 */
export const UserPersonalityDocumentSchema = documentSchema;

export const parseUserPersonalityDocument = (
  value: unknown,
  allowedIds: PersonalityInputIds,
): UserPersonalityDocument => {
  const document = documentSchema.parse(value);
  const attributed = requireUserAttribution(document);
  const unknownRefs = allEvidence(document).flatMap((evidence) =>
    invalidRefs(evidence, allowedIds),
  );

  if (unknownRefs.length > 0) {
    throw new z.ZodError([
      {
        code: 'custom',
        message: `evidence references IDs outside this extraction round: ${unknownRefs.join(', ')}`,
        path: ['evidence'],
      },
    ]);
  }

  return attributed;
};

export const parseUserPersonalityDocumentSafe = (
  value: unknown,
  allowedIds: PersonalityInputIds,
) => {
  try {
    return { data: parseUserPersonalityDocument(value, allowedIds), success: true as const };
  } catch (error) {
    return { error: error as z.ZodError, success: false as const };
  }
};

export type { PersonalityBigFiveAspect, PersonalityBigFiveDomain, PersonalityBigFiveFacet };
