import type {
  PersonalityBigFiveAspect,
  PersonalityBigFiveDomain,
  PersonalityBigFiveFacet,
  PersonalityCognitiveFunction,
  PersonalityMbtiType,
  PersonalityStepIIFacet,
  UserPersonalityDocument,
  UserPersonalityEvidence,
} from '@lobechat/types';
import { z } from 'zod';

const boundedNumber = (max: number) => z.number().finite().min(0).max(max);

const NonEmptyString = z.string().trim().min(1);

const traitPath = z
  .string()
  .regex(
    /^(document\.conclusion|mbti\.cognitiveFunctions\.(?:Se|Si|Ne|Ni|Te|Ti|Fe|Fi)|mbti\.stepIIFacets\.[a-z-]+|bigFive\.facets\.[OCEAN][1-6])$/,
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

const cognitiveFunction = z.enum(['Se', 'Si', 'Ne', 'Ni', 'Te', 'Ti', 'Fe', 'Fi']);
const stepIIFacet = z.enum([
  'abstract-concrete',
  'accommodating-assertive',
  'act-imagine',
  'adhoc-systematic',
  'administrator-entrepreneur',
  'aggressive-peaceful',
  'change-excitement-seeking',
  'compassionate-logical',
  'compliant-dominant',
  'considerate-forceful',
  'controlling-informative',
  'enjoy-abstract',
  'enthusiastic-quiet',
  'exhausting-relaxed',
  'inclusive-logical',
  'judicial-intellectual',
  'leisurely-busy',
  'literary-technical',
  'orderly-unrestricted',
  'reflective-reactive',
]);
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

const assessmentShape = {
  confidence: boundedNumber(1),
  evidence: z.array(evidenceSchema),
  strength: boundedNumber(5),
};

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
      .optional(),
    domains: z.array(
      z.object({
        confidence: boundedNumber(1),
        domain: z.enum(['O', 'C', 'E', 'A', 'N']),
        score: boundedNumber(100),
      }),
    ),
    facets: z.array(
      z.object({
        confidence: boundedNumber(1),
        evidence: z.array(evidenceSchema),
        facet: bigFiveFacet,
        score: boundedNumber(100),
      }),
    ),
  }),
  conclusion: NonEmptyString,
  evidence: z.array(evidenceSchema),
  mbti: z.object({
    cognitiveFunctions: z.array(
      z.object({
        ...assessmentShape,
        function: cognitiveFunction,
        position: z.number().int().min(1).max(8),
      }),
    ),
    stepIIFacets: z.array(
      z.object({
        ...assessmentShape,
        pole: stepIIFacet,
      }),
    ),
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
  }),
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
  ...document.evidence,
  ...document.bigFive.facets.flatMap(
    (facet: UserPersonalityDocument['bigFive']['facets'][number]) => facet.evidence,
  ),
  ...document.mbti.cognitiveFunctions.flatMap(
    (assessment: UserPersonalityDocument['mbti']['cognitiveFunctions'][number]) =>
      assessment.evidence,
  ),
  ...document.mbti.stepIIFacets.flatMap(
    (facet: UserPersonalityDocument['mbti']['stepIIFacets'][number]) => facet.evidence,
  ),
];

/**
 * Runtime extraction contract. `UserPersonalityDocumentSchema` matches the stored document
 * shape; `parseUserPersonalityDocument` additionally binds every evidence reference to the
 * IDs that were actually supplied in this extraction round.
 */
export const UserPersonalityDocumentSchema = documentSchema;

export type ExtractedPersonalityDocument = z.infer<typeof documentSchema>;

export const parseUserPersonalityDocument = (
  value: unknown,
  allowedIds: PersonalityInputIds,
): UserPersonalityDocument => {
  const document = documentSchema.parse(value);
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

  return document;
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
  PersonalityStepIIFacet,
};
