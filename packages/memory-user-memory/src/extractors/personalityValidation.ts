import type { UserPersonalityDocument, UserPersonalityEvidence } from '@lobechat/types';

import type { PersonalityInputIds } from '../schemas/personality';
import {
  parseUserPersonalityDocument,
  UserPersonalityDocumentSchema,
} from '../schemas/personality';

export interface PersonalityExtractionOutput {
  [key: string]: unknown;
  document?: unknown;
  step1?: unknown;
  step2?: unknown;
}

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === 'object' && value !== null && !Array.isArray(value);

const unwrapDocument = (output: PersonalityExtractionOutput): unknown => {
  const stepTwo = output.step2;
  const nestedDocument = isRecord(stepTwo) ? stepTwo.document : undefined;
  return output.document ?? nestedDocument ?? output;
};

const isSupportedEvidence = (item: unknown) =>
  isRecord(item) &&
  typeof item.quote === 'string' &&
  item.quote.trim().length > 0 &&
  typeof item.rationale === 'string' &&
  item.rationale.trim().length > 0;

const lowerConfidence = (value: unknown, evidence: unknown[]) =>
  evidence.length === 0 && typeof value === 'number' ? Math.min(value, 0.2) : value;

const pruneMalformedEvidence = (value: unknown): unknown => {
  if (!isRecord(value)) return value;

  const pruneList = (list: unknown): unknown[] =>
    Array.isArray(list) ? list.filter(isSupportedEvidence) : [];

  const pruned: Record<string, unknown> = {
    ...value,
  };

  if (isRecord(value.bigFive)) {
    pruned.bigFive = {
      ...value.bigFive,
      facets: Array.isArray(value.bigFive.facets)
        ? value.bigFive.facets.map((facet) => {
            if (!isRecord(facet)) return facet;
            const evidence = pruneList(facet.evidence);
            return {
              ...facet,
              confidence: lowerConfidence(facet.confidence, evidence),
              evidence,
            };
          })
        : value.bigFive.facets,
    };
  }

  if (isRecord(value.mbti)) {
    const pruneAssessments = (list: unknown) =>
      Array.isArray(list)
        ? list.map((assessment) => {
            if (!isRecord(assessment)) return assessment;
            const evidence = pruneList(assessment.evidence);
            return {
              ...assessment,
              confidence: lowerConfidence(assessment.confidence, evidence),
              evidence,
            };
          })
        : list;
    pruned.mbti = {
      ...value.mbti,
      cognitiveFunctions: pruneAssessments(value.mbti.cognitiveFunctions),
    };
  }

  return pruned;
};

const evidenceLists = (document: UserPersonalityDocument): UserPersonalityEvidence[][] => [
  ...document.bigFive.facets.map((facet) => facet.evidence),
  ...document.mbti.cognitiveFunctions.map((assessment) => assessment.evidence),
];

/** Total evidence items across the document and every trait assessment. */
export const countPersonalityEvidence = (document: UserPersonalityDocument): number =>
  evidenceLists(document).reduce((total, evidence) => total + evidence.length, 0);

/**
 * A claim without a quotation is not a personality observation. When one appears it is removed
 * from that facet/function assessment rather than being kept as an unsupported assertion.
 */
const dropUnsupportedEvidence = (
  document: UserPersonalityDocument,
): {
  document: UserPersonalityDocument;
  dropped: number;
} => {
  let dropped = 0;

  const keepSupported = (evidence: UserPersonalityEvidence[]): UserPersonalityEvidence[] => {
    const kept = evidence.filter(
      (item) => item.quote.trim().length > 0 && item.rationale.trim().length > 0,
    );
    dropped += evidence.length - kept.length;
    return kept;
  };

  return {
    document: {
      ...document,
      bigFive: {
        ...document.bigFive,
        facets: document.bigFive.facets.map((facet) => {
          const evidence = keepSupported(facet.evidence);
          return {
            ...facet,
            confidence: evidence.length === 0 ? Math.min(facet.confidence, 0.2) : facet.confidence,
            evidence,
          };
        }),
      },
      mbti: {
        ...document.mbti,
        cognitiveFunctions: document.mbti.cognitiveFunctions.map((assessment) => {
          const evidence = keepSupported(assessment.evidence);
          return {
            ...assessment,
            confidence:
              evidence.length === 0 ? Math.min(assessment.confidence, 0.2) : assessment.confidence,
            evidence,
          };
        }),
      },
    },
    dropped,
  };
};

export const validatePersonalityOutput = (
  output: PersonalityExtractionOutput,
  allowedIds: PersonalityInputIds,
): UserPersonalityDocument => {
  const raw = pruneMalformedEvidence(unwrapDocument(output));
  const parsed = UserPersonalityDocumentSchema.parse(raw) as UserPersonalityDocument;
  const { document, dropped } = dropUnsupportedEvidence(parsed);

  return parseUserPersonalityDocument(dropped > 0 ? document : raw, allowedIds);
};

export const isPersonalityDocument = (value: unknown): value is UserPersonalityDocument =>
  UserPersonalityDocumentSchema.safeParse(value).success;
