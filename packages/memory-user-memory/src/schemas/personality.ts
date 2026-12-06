import type {
  PersonalityBigFiveAspect,
  PersonalityBigFiveDomain,
  PersonalityBigFiveDomainLevel,
  PersonalityBigFiveFacet,
  PersonalityCognitiveFunction,
  PersonalityMbtiType,
  UserPersonalityBigFiveAspectScore,
  UserPersonalityBigFiveDomainScore,
  UserPersonalityDocument,
  UserPersonalityEvidence,
} from '@lobechat/types';
import {
  PERSONALITY_BIG_FIVE_ASPECTS,
  PERSONALITY_BIG_FIVE_DOMAINS,
  PERSONALITY_BIG_FIVE_FACETS,
  PERSONALITY_COGNITIVE_FUNCTIONS,
} from '@lobechat/types';
import { z } from 'zod';

import type { PersonalityFunctionPosition, PersonalityFunctionStrengths } from './personalityStack';
import { deriveTypeFromStack, validateFunctionStack } from './personalityStack';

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

/** One model-scored cognitive function, as call B reports it. */
export interface PersonalityCognitiveFunctionMeasurement {
  confidence: number;
  function: PersonalityCognitiveFunction;
  strength: number;
}

/** Everything the contract derives in code instead of asking the model for it. */
export interface DerivedPersonalityValues {
  aspects: UserPersonalityBigFiveAspectScore[];
  domains: UserPersonalityBigFiveDomainScore[];
  positions: PersonalityFunctionPosition[];
  type: PersonalityMbtiType;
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
 * Derives aspects, domains, levels, MBTI type and the eight positions from the model's raw
 * measurements. Scores are rounded averages, so a domain is the mean of its six facets and an
 * aspect the mean of its three; confidences stay unrounded averages on the same groups.
 */
export const computeDerivedValues = (
  facets: readonly PersonalityFacetMeasurement[],
  cognitiveFunctions: readonly PersonalityCognitiveFunctionMeasurement[],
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
    const group = groupOf(PERSONALITY_BIG_FIVE_FACETS.filter((facet) => facet.startsWith(domain)));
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

  const strengths = Object.fromEntries(
    cognitiveFunctions.map((item) => [item.function, item.strength]),
  ) as PersonalityFunctionStrengths;
  const derivation = deriveTypeFromStack(strengths);

  return { aspects, domains, positions: derivation.positions, type: derivation.type };
};

const domainLevel = z.enum(['low', 'medium', 'high']);

const traitPath = z
  .string()
  .regex(
    /^(document\.conclusion|mbti\.cognitiveFunctions\.(?:Se|Si|Ne|Ni|Te|Ti|Fe|Fi)|bigFive\.facets\.[OCEAN][1-6])$/,
    'traitRef must be a known evidence path such as mbti.cognitiveFunctions.Ne or bigFive.facets.C6',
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
 * Model-facing mirror of `evidenceSchema`: the same fields and constraints, but with the
 * timestamp as an ISO date-time string so the shape can be converted to JSON Schema for
 * structured generation. Runtime parsing still uses `evidenceSchema` above.
 */
const evidenceInputSchema = evidenceSchema.extend({
  capturedAt: z.string().datetime(),
});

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

const cognitiveFunction = z.enum(['Se', 'Si', 'Ne', 'Ni', 'Te', 'Ti', 'Fe', 'Fi']);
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

/**
 * Facet → aspect split of every Big Five domain: the six facets of a domain form two
 * three-facet aspects. This follows the NEO-PI-R facet grouping that DeYoung, Quilty &
 * Peterson (2007) used when they named the ten aspects, so an aspect is always exactly
 * half of its domain and its score is arithmetic, not a second model judgement.
 */
export const PERSONALITY_ASPECT_FACETS: Record<
  PersonalityBigFiveAspect,
  readonly PersonalityBigFiveFacet[]
> = {
  'A-Compassion': ['A1', 'A2', 'A3'],
  'A-Politeness': ['A4', 'A5', 'A6'],
  'C-Orderliness': ['C1', 'C2', 'C3'],
  'C-Productivity': ['C4', 'C5', 'C6'],
  'E-Assertiveness': ['E1', 'E2', 'E3'],
  'E-Enthusiasm': ['E4', 'E5', 'E6'],
  'N-Emotionality': ['N1', 'N2', 'N3'],
  'N-Withdrawal': ['N4', 'N5', 'N6'],
  'O-Intellect': ['O1', 'O2', 'O5'],
  'O-OpennessToExperience': ['O3', 'O4', 'O6'],
};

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

interface MbtiStackInput {
  cognitiveFunctions: Array<{
    function: PersonalityCognitiveFunction;
    position: number;
    strength: number;
  }>;
  type: PersonalityMbtiType;
}

const samePositions = (
  left: readonly PersonalityFunctionPosition[],
  right: readonly PersonalityFunctionPosition[],
): boolean =>
  left.length === right.length &&
  left.every(
    (item, index) =>
      item.function === right[index]?.function && item.position === right[index]?.position,
  );

/**
 * A stored/extracted document must keep `type`, the eight positions and the measured
 * strengths mutually consistent. Type and positions are never accepted as independent fields.
 */
const validateMbtiStack = (mbti: MbtiStackInput, ctx: z.RefinementCtx) => {
  try {
    const supplied = validateFunctionStack(mbti.cognitiveFunctions);
    if (supplied.type !== mbti.type) {
      ctx.addIssue({
        code: 'custom',
        message: `MBTI type ${mbti.type} is not implied by positions 1-2 (${supplied.dominant}, ${supplied.auxiliary}); expected ${supplied.type}.`,
        path: ['type'],
      });
      return;
    }

    const strengths = Object.fromEntries(
      mbti.cognitiveFunctions.map((item) => [item.function, item.strength]),
    ) as PersonalityFunctionStrengths;
    const derived = deriveTypeFromStack(strengths);
    if (!samePositions(derived.positions, supplied.positions)) {
      ctx.addIssue({
        code: 'custom',
        message: `Positions do not match the stack derived from strengths (expected ${derived.positions
          .map((item) => item.function)
          .join(' ')}).`,
        path: ['cognitiveFunctions'],
      });
    }
  } catch (error) {
    ctx.addIssue({
      code: 'custom',
      message: error instanceof Error ? error.message : String(error),
      path: ['cognitiveFunctions'],
    });
  }
};

const assessmentShape = {
  confidence: boundedNumber(1),
  evidence: z.array(evidenceSchema),
  strength: boundedNumber(5),
};

const assessmentInputShape = {
  ...assessmentShape,
  evidence: z.array(evidenceInputSchema),
};

/**
 * Model-facing evidence for one scored item. `capturedAt` is an ISO date-time like every other
 * model-facing evidence schema; the stored evidence shape is built by the extractor.
 */
const stepEvidenceSchema = z.object({
  capturedAt: z.string().datetime().optional(),
  messageId: z.string().optional(),
  quote: NonEmptyString,
  rationale: NonEmptyString,
  sourceId: z.string().optional(),
});

/**
 * Call A — Big Five facet scoring only. Aspects, domains and levels are never requested from the
 * model: `computeDerivedValues` derives them from these 30 scores.
 */
export const bigFiveStepSchema = z.object({
  facets: z
    .array(
      z.object({
        confidence: boundedNumber(1),
        evidence: z.array(stepEvidenceSchema),
        facet: bigFiveFacet,
        score: boundedNumber(100),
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
 * Call B — cognitive-function strengths only. The four-letter type and the eight positions come
 * from `deriveTypeFromStack`, never from the model.
 */
export const mbtiStepSchema = z.object({
  cognitiveFunctions: z
    .array(
      z.object({
        confidence: boundedNumber(1),
        evidence: z.array(stepEvidenceSchema),
        function: cognitiveFunction,
        strength: boundedNumber(5),
      }),
    )
    .min(8)
    .superRefine((functions, ctx) => {
      exactKeySet(
        PERSONALITY_COGNITIVE_FUNCTIONS,
        'cognitiveFunctions.function',
        functions.map((item) => item.function),
        ctx,
      );
    }),
});

/** Call C — the written conclusion alone; it reads the merged structure, not the conversation. */
export const conclusionStepSchema = z.object({
  conclusion: NonEmptyString,
});

export type BigFiveStep = z.infer<typeof bigFiveStepSchema>;
export type MbtiStep = z.infer<typeof mbtiStepSchema>;
export type ConclusionStep = z.infer<typeof conclusionStepSchema>;
const documentSchema = z.object({
  bigFive: z.object({
    aspects: z
      .array(
        z.object({
          aspect: bigFiveAspect,
          confidence: boundedNumber(1),
          score: boundedNumber(100),
        }),
      )
      .min(10)
      .superRefine((aspects, ctx) => {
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
      .min(5)
      .superRefine((domains, ctx) => {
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
      .min(30)
      .superRefine((facets, ctx) => {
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
      cognitiveFunctions: z
        .array(
          z.object({
            ...assessmentShape,
            function: cognitiveFunction,
            position: z.number().int().min(1).max(8),
          }),
        )
        .min(8)
        .superRefine((functions, ctx) => {
          exactKeySet(
            PERSONALITY_COGNITIVE_FUNCTIONS,
            'mbti.cognitiveFunctions.function',
            functions.map((item) => item.function),
            ctx,
          );
        }),
      type: z
        .enum([
          'INTJ',
          'INTP',
          'ENTJ',
          'ENTP',
          'INFJ',
          'INFP',
          'ENFJ',
          'ENFP',
          'ISTJ',
          'ISFJ',
          'ESTJ',
          'ESFJ',
          'ISTP',
          'ISFP',
          'ESTP',
          'ESFP',
        ])
        .transform((value): PersonalityMbtiType => value),
    })
    .superRefine(validateMbtiStack),
}) satisfies z.ZodType<UserPersonalityDocument>;

/** Model-facing mirror of `documentSchema` for strict structured generation. */
const documentInputSchema = z.object({
  bigFive: z.object({
    aspects: z
      .array(
        z.object({
          aspect: bigFiveAspect,
          confidence: boundedNumber(1),
          score: boundedNumber(100),
        }),
      )
      .min(10)
      .superRefine((aspects, ctx) => {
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
      .min(5)
      .superRefine((domains, ctx) => {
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
          evidence: z.array(evidenceInputSchema),
          facet: bigFiveFacet,
          score: boundedNumber(100),
        }),
      )
      .min(30)
      .superRefine((facets, ctx) => {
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
      cognitiveFunctions: z
        .array(
          z.object({
            ...assessmentInputShape,
            function: cognitiveFunction,
            position: z.number().int().min(1).max(8),
          }),
        )
        .min(8)
        .superRefine((functions, ctx) => {
          exactKeySet(
            PERSONALITY_COGNITIVE_FUNCTIONS,
            'mbti.cognitiveFunctions.function',
            functions.map((item) => item.function),
            ctx,
          );
        }),
      type: z.enum([
        'INTJ',
        'INTP',
        'ENTJ',
        'ENTP',
        'INFJ',
        'INFP',
        'ENFJ',
        'ENFP',
        'ISTJ',
        'ISFJ',
        'ESTJ',
        'ESFJ',
        'ISTP',
        'ISFP',
        'ESTP',
        'ESFP',
      ]),
    })
    .superRefine(validateMbtiStack),
});

/**
 * Step 2 contract: aggregation only. Evidence is produced in Step 1 and inherited per trait;
 * the MBTI type, cognitive-function strengths and positions are derived from Step 1 by the
 * extractor, so Step 2 must not (and cannot) generate them independently.
 */
export const personalitySynthesisDocumentSchema = z.object({
  bigFive: z.object({
    aspects: z
      .array(
        z.object({
          aspect: bigFiveAspect,
          confidence: boundedNumber(1),
          score: boundedNumber(100),
        }),
      )
      .min(10)
      .superRefine((aspects, ctx) => {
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
          score: boundedNumber(100),
        }),
      )
      .min(5)
      .superRefine((domains, ctx) => {
        exactKeySet(
          PERSONALITY_BIG_FIVE_DOMAINS,
          'bigFive.domains.domain',
          domains.map((item) => item.domain),
          ctx,
        );
      }),
    facets: z
      .array(
        z.object({
          confidence: boundedNumber(1),
          facet: bigFiveFacet,
          score: boundedNumber(100),
        }),
      )
      .min(30)
      .superRefine((facets, ctx) => {
        exactKeySet(
          PERSONALITY_BIG_FIVE_FACETS,
          'bigFive.facets.facet',
          facets.map((item) => item.facet),
          ctx,
        );
      }),
  }),
});

export type PersonalitySynthesisDocument = z.infer<typeof personalitySynthesisDocumentSchema>;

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
  ...document.mbti.cognitiveFunctions.flatMap(
    (assessment: UserPersonalityDocument['mbti']['cognitiveFunctions'][number]) =>
      assessment.evidence,
  ),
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
      cognitiveFunctions: document.mbti.cognitiveFunctions.map((assessment) => {
        const evidence = attributed(assessment.evidence);
        return {
          ...assessment,
          confidence: lowerConfidence(assessment.confidence, evidence),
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
export { documentInputSchema as PersonalityDocumentSchema };

export type ExtractedPersonalityDocument = z.infer<typeof documentSchema>;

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

export type {
  PersonalityBigFiveAspect,
  PersonalityBigFiveDomain,
  PersonalityBigFiveFacet,
  PersonalityCognitiveFunction,
};
