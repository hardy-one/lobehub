import { renderPlaceholderTemplate } from '@lobechat/context-engine';
import type { ModelRuntime } from '@lobechat/model-runtime';
import type {
  PersonalityBigFiveFacet,
  PersonalityConfirmation,
  PersonalityDimensionClarity,
  PersonalityDimensionKey,
  PersonalityDimensionTrend,
  PersonalityMbtiType,
  UserPersonalityDimensionJudgement,
  UserPersonalityDocument,
  UserPersonalityEvidence,
} from '@lobechat/types';
import {
  normalizePersonalityDocument,
  PERSONALITY_DIMENSION_KEYS,
  PERSONALITY_DIMENSION_POLES,
  PERSONALITY_UNDETERMINED_LEAN,
  RequestTrigger,
} from '@lobechat/types';

import {
  buildPersonalityBigFivePrompt,
  buildPersonalityConclusionPrompt,
  buildPersonalityMbtiPrompt,
  type PersonalityConclusionInput,
  personalityConclusionPrompt,
  personalityPrompt,
} from '../prompts/layers/personality';
import {
  type BigFiveStep,
  bigFiveStepSchema,
  computeDerivedValues,
  type ConclusionStep,
  conclusionStepSchema,
  type DimensionsStep,
  dimensionsStepSchema,
  isPersonalityMbtiTypeWithUnknowns,
  parseUserPersonalityDocument,
  type PersonalityInputIds,
} from '../schemas/personality';
import {
  dimensionsFromLegacyType,
  type PersonalityDimensionPending,
  type PersonalityDimensionSwitch,
  resolveTypeFromDimensions,
} from '../schemas/personalityStack';
import type { PersonalityExtractorOptions, PersonalityExtractorTemplateProps } from '../types';
import { buildGenerateObjectSchema } from '../utils/zod';
import { BaseMemoryExtractor, type BaseMemoryExtractorConfig, parseModelOutput } from './base';

const bigFiveGenerateObjectSchema = buildGenerateObjectSchema(bigFiveStepSchema, {
  name: 'personality_big_five',
  strict: true,
});
const dimensionsGenerateObjectSchema = buildGenerateObjectSchema(dimensionsStepSchema, {
  name: 'personality_dimensions',
  strict: true,
});
const conclusionGenerateObjectSchema = buildGenerateObjectSchema(conclusionStepSchema, {
  name: 'personality_conclusion',
  strict: true,
});

type MeasurementEvidence = BigFiveStep['facets'][number]['evidence'][number];

export type PersonalityExtractionSource = 'carried-over' | 'fresh';

export interface PersonalityExtractionSources {
  bigFive: PersonalityExtractionSource;
  mbti: PersonalityExtractionSource;
}

/** Facet ids, used to name the items rule 1 touched in `metadata`. */
export interface PersonalityItemNames {
  facets: PersonalityBigFiveFacet[];
}

/**
 * Facet-level carry-overs, keyed by the reason they happened. Both reasons share the same
 * metadata field so a reader never has to reconcile two independent lists of inherited facets.
 */
export interface PersonalityFacetCarryOvers {
  'no-evidence': PersonalityBigFiveFacet[];
  'unattributed-evidence': PersonalityBigFiveFacet[];
}

/**
 * Facets whose score comes from neither this round nor the previous revision: both lacked
 * usable evidence, so the score sits at the unsupported midpoint.
 */
export interface PersonalityUnmeasuredFacets {
  facets: PersonalityBigFiveFacet[];
}

export interface PersonalityExtractionOutcome {
  /**
   * Per-item carry-overs inside an otherwise freshly measured half, keyed by why this round's
   * measurement could not support the facet. A wholly carried half is named by `sources` instead.
   */
  carriedOver: PersonalityFacetCarryOvers;
  /**
   * `metadata.confirmation` for the next round: the quotation fingerprints counted per dimension.
   * The service persists it verbatim; a quotation that is already here can never count again. A
   * dimension is always present, so an empty `counted` list marks it as tracked with nothing spent.
   */
  confirmation: PersonalityConfirmation;
  /** The four resolved judgements behind `document.mbti.type`, `X` dimensions included. */
  dimensions: Array<{
    clarity: PersonalityDimensionClarity;
    dimension: PersonalityDimensionKey;
    lean: string;
  }>;
  document: UserPersonalityDocument;
  /** `true` when at least three dimensions stayed `X`; the service must not persist such a round. */
  insufficientDimensions: boolean;
  /** Candidates a differing letter still needs a second clear round for, keyed by dimension. */
  pending: PersonalityDimensionPending;
  reasoning: string;
  sources: PersonalityExtractionSources;
  /** The dimension whose letter moved this round; `null` when no letter moved. */
  typeSwitch: null | PersonalityDimensionSwitch;
  /**
   * Items nothing measured: this round had no evidence for them and the previous revision had no
   * value to inherit, so they were written at the unsupported floor (50).
   */
  unmeasured: PersonalityUnmeasuredFacets;
  /**
   * Statements the code had to override because they broke the trend contract (a repeated
   * quotation reported as `stronger`, `new` over an existing judgement, a hint reported as a
   * confirmation). Logged by the service; never thrown, never silently ignored.
   */
  warnings: string[];
}

/**
 * Extractor config for one v3 round. Calls A (Big Five) and B (MBTI dimensions) share
 * `model` / `modelRuntime`; call C (conclusion) may run on its own writer model, defaulting to the
 * measurement pair when no separate runtime is supplied.
 */
export interface PersonalityExtractorConfig extends BaseMemoryExtractorConfig {
  /** Model that writes the conclusion (call C). Falls back to `model`. */
  conclusionModel?: string;
  /** Runtime that serves the conclusion call. Falls back to `modelRuntime`. */
  conclusionModelRuntime?: ModelRuntime;
}

/** The material fields a v3 extraction round reads. */
export interface PersonalityExtractionMaterial {
  language?: string;
  messageIds?: string[];
  recentMessages?: string;
  retrievedContexts?: string[];
  retrievedIdentitiesContext?: string;
  sessionDate?: string;
  sourceIds?: string[];
  topK?: number;
  username?: string;
}

/**
 * Extraction options for the v3 path: either the flat extractor options or one `material` object,
 * plus the previous persisted document (or `null`). The service owns the previous revision number
 * and expands `carried-over` into `carried-over:<n>` when it records `metadata.sources`.
 */
export interface PersonalityV3ExtractorOptions extends PersonalityExtractorOptions {
  material?: PersonalityExtractionMaterial;
  /**
   * `metadata.confirmation` of the previous revision: the quotation fingerprints already counted.
   * A dimension with an entry here — even an empty window — is deduped against this alone; the
   * previous document's own evidence is only a fallback for a dimension without one, because a
   * `same` round keeps re-storing quotations it never spent.
   */
  previousConfirmation?: PersonalityConfirmation;
  /** `metadata.pending` of the previous revision, so a held letter keeps its round count. */
  previousPending?: PersonalityDimensionPending;
  previousProfile?: null | UserPersonalityDocument;
}

/** One named v3 extraction round: the material to read plus the previous persisted document. */
export interface PersonalityExtractionRequest {
  material: PersonalityExtractionMaterial;
  /**
   * `metadata.confirmation` of `previousProfile`; a dimension is omitted only when the row predates
   * the window, so an empty `counted` list still marks it as tracked.
   */
  previousConfirmation?: PersonalityConfirmation;
  /** `metadata.pending` of `previousProfile`; omitted when it carried no candidate. */
  previousPending?: PersonalityDimensionPending;
  previousProfile: null | UserPersonalityDocument;
}

interface MeasuredFacet {
  confidence: number;
  evidence: UserPersonalityEvidence[];
  facet: PersonalityBigFiveFacet;
  score: number;
}

/**
 * One merged MBTI judgement: the lean and clarity, the trend the model stated against the previous
 * revision, and the quotations that survive attribution. A carried-over judgement has no trend —
 * nothing was stated this round, which the resolver reads as `same`.
 */
interface MeasuredDimension {
  clarity: PersonalityDimensionClarity;
  dimension: PersonalityDimensionKey;
  evidence: UserPersonalityEvidence[];
  lean: string;
  trend?: PersonalityDimensionTrend;
}

type MeasurementOutcome<T> = { data: T; ok: true } | { ok: false; reason: string };

type PersonalityDocumentBase = Omit<UserPersonalityDocument, 'conclusion'>;

const errorMessage = (error: unknown): string =>
  error instanceof Error ? error.message : String(error);

const assertRange = (value: number, min: number, max: number, label: string): void => {
  if (!Number.isFinite(value) || value < min || value > max) {
    throw new Error(`${label} must be a finite number in [${min}, ${max}], received ${value}.`);
  }
};

const assertMeasurementEvidence = (
  items: readonly MeasurementEvidence[],
  allowed: PersonalityInputIds,
  label: string,
): void => {
  const messageIds = new Set(allowed.messageIds);
  const sourceIds = new Set(allowed.sourceIds);

  items.forEach((item, index) => {
    if (!item.messageId && !item.sourceId) {
      throw new Error(
        `${label} evidence item ${index + 1} cites neither a messageId nor a sourceId from this round.`,
      );
    }
    if (item.messageId && !messageIds.has(item.messageId)) {
      throw new Error(
        `${label} evidence item ${index + 1} cites messageId outside this round: ${item.messageId}.`,
      );
    }
    if (item.sourceId && !sourceIds.has(item.sourceId)) {
      throw new Error(
        `${label} evidence item ${index + 1} cites sourceId outside this round: ${item.sourceId}.`,
      );
    }
  });
};

/** Rejects a Big Five measurement before merge; the whole A path becomes null on failure. */
export const validateBigFiveMeasurement = (
  step: BigFiveStep,
  allowed: PersonalityInputIds,
): BigFiveStep => {
  const evidence = step.facets.flatMap((facet) => facet.evidence);
  if (evidence.length === 0) {
    throw new Error('Big Five measurement returned no evidence.');
  }

  assertMeasurementEvidence(evidence, allowed, 'Big Five');
  for (const facet of step.facets) {
    assertRange(facet.score, 0, 100, `Big Five facet ${facet.facet} score`);
    assertRange(facet.confidence, 0, 1, `Big Five facet ${facet.facet} confidence`);
  }

  return step;
};

/**
 * Rejects an MBTI measurement before merge; the whole B path becomes null on failure.
 *
 * The judgements are the only input to the type, so a dimension the material does not quote must
 * arrive as `undetermined`, and a round that decides nothing is not adoptable: it would replace a
 * stored profile with four `X`.
 */
export const validateDimensionMeasurement = (
  step: DimensionsStep,
  allowed: PersonalityInputIds,
): DimensionsStep => {
  const seen = new Set<PersonalityDimensionKey>();

  for (const item of step.dimensions) {
    if (seen.has(item.dimension)) {
      throw new Error(`MBTI measurement reported dimension ${item.dimension} more than once.`);
    }
    seen.add(item.dimension);

    if (item.lean === PERSONALITY_UNDETERMINED_LEAN) {
      if (item.clarity !== 'undetermined') {
        throw new Error(
          `Dimension ${item.dimension} reports no lean, so its clarity must be undetermined.`,
        );
      }
      if (item.trend !== 'same') {
        throw new Error(
          `Dimension ${item.dimension} reports no lean, so its trend must be same; received ${item.trend}.`,
        );
      }
      continue;
    }

    if (!PERSONALITY_DIMENSION_POLES[item.dimension].includes(item.lean)) {
      throw new Error(
        `Lean ${item.lean} is not a pole of ${item.dimension}: expected ${PERSONALITY_DIMENSION_POLES[
          item.dimension
        ].join(' or ')}, or ${PERSONALITY_UNDETERMINED_LEAN}.`,
      );
    }
    // `same` is the one trend that may arrive without a quotation: it states that nothing changed.
    // Every other trend claims a change and therefore has to be argued from this round's material.
    if (item.trend !== 'same' && item.evidence.length === 0) {
      throw new Error(
        `Dimension ${item.dimension} states trend ${item.trend} without a quotation; only same may carry no evidence.`,
      );
    }
  }

  const missing = PERSONALITY_DIMENSION_KEYS.filter((dimension) => !seen.has(dimension));
  if (missing.length > 0) {
    throw new Error(`MBTI measurement is missing dimensions: ${missing.join(', ')}.`);
  }

  assertMeasurementEvidence(
    step.dimensions.flatMap((item) => item.evidence),
    allowed,
    'MBTI',
  );

  const decided = step.dimensions.filter((item) => item.lean !== PERSONALITY_UNDETERMINED_LEAN);
  if (decided.length === 0) {
    throw new Error(
      'MBTI measurement left every dimension undetermined; at least one dimension must be measured.',
    );
  }

  return step;
};

const resolveEvidenceDate = (capturedAt?: string, sessionDate?: string): Date => {
  if (capturedAt) {
    const parsed = new Date(capturedAt);
    if (!Number.isNaN(parsed.getTime())) return parsed;
  }

  if (sessionDate) {
    const parsed = new Date(sessionDate);
    if (!Number.isNaN(parsed.getTime())) return parsed;
  }

  return new Date();
};

const toDocumentEvidence = (
  items: readonly MeasurementEvidence[],
  traitRef: string,
  sessionDate?: string,
): UserPersonalityEvidence[] =>
  items.map((item) => ({
    capturedAt: resolveEvidenceDate(item.capturedAt, sessionDate),
    messageIds: item.messageId ? [item.messageId] : [],
    quote: item.quote,
    rationale: item.rationale,
    sourceIds: item.sourceId ? [item.sourceId] : [],
    traitRef,
    weight: 1,
  }));

const freshFacets = (step: BigFiveStep, sessionDate?: string): MeasuredFacet[] =>
  step.facets.map((facet) => ({
    confidence: facet.confidence,
    evidence: toDocumentEvidence(facet.evidence, `bigFive.facets.${facet.facet}`, sessionDate),
    facet: facet.facet,
    score: facet.score,
  }));

const freshDimensions = (step: DimensionsStep, sessionDate?: string): MeasuredDimension[] =>
  step.dimensions.map((judgement) => ({
    clarity: judgement.clarity,
    dimension: judgement.dimension,
    evidence: toDocumentEvidence(
      judgement.evidence,
      `mbti.dimensions.${judgement.dimension}`,
      sessionDate,
    ),
    lean: judgement.lean,
    trend: judgement.trend,
  }));

/** Carries the previous document's facets verbatim, evidence included. */
const carriedFacets = (document: UserPersonalityDocument): MeasuredFacet[] =>
  document.bigFive.facets.map((facet) => ({
    confidence: facet.confidence,
    evidence: facet.evidence.map((item) => ({ ...item })),
    facet: facet.facet,
    score: facet.score,
  }));

/**
 * A document extracted before per-dimension judgements existed carries only its four-letter type
 * and eight cognitive-function assessments. The letters are read back as `weak` judgements and the
 * old function evidence is attached to them, so a carried-over round neither retires a stored
 * letter nor aborts for a missing per-dimension evidence array.
 */
const carriedDimensions = (document: UserPersonalityDocument): MeasuredDimension[] => {
  const stored = document.mbti.dimensions ?? [];

  if (stored.length > 0) {
    return stored.map((judgement) => ({
      clarity: judgement.clarity,
      dimension: judgement.dimension,
      evidence: judgement.evidence.map((item) => ({ ...item })),
      lean: judgement.lean,
    }));
  }

  const legacy = document.mbti as UserPersonalityDocument['mbti'] & {
    cognitiveFunctions?: Array<{ evidence: UserPersonalityEvidence[] }>;
  };
  const legacyEvidence = (legacy.cognitiveFunctions ?? []).flatMap((assessment) =>
    assessment.evidence.map((item) => ({ ...item })),
  );
  const judgements = dimensionsFromLegacyType(document.mbti.type);

  // Every old function quotation supported one of the four letters; the per-dimension path did not
  // exist yet, so the reconstructed judgements share the round's quotations under their new refs.
  return judgements.map((judgement) => ({
    clarity: judgement.clarity,
    dimension: judgement.dimension,
    evidence: legacyEvidence.map((item) => ({
      ...item,
      traitRef: `mbti.dimensions.${judgement.dimension}`,
    })),
    lean: judgement.lean,
  }));
};

/**
 * Score given to a facet whose measurement carries no evidence and for which the previous revision
 * has no facet to inherit from. 50 is the scale midpoint: it claims neither a high nor a low
 * tendency, which is all an unsupported facet can honestly say.
 */
const UNSUPPORTED_FACET_SCORE = 50;

/**
 * Whether an item still carries usable evidence. The stored evidence shape requires a non-empty
 * quote, but an item can reach this layer with entries whose text was emptied, and counting array
 * length alone would let such an item pass as supported. Emptiness here means "no quotation left",
 * not "no array entries".
 */
const hasEvidenceContent = (evidence: readonly UserPersonalityEvidence[]): boolean =>
  evidence.some((item) => item.quote.trim().length > 0);

/**
 * Rule 1 for Big Five: a facet the model scored without evidence was not measured this round, so
 * its previous score (with the evidence that supported it, and the confidence attached to it) is
 * carried over instead of the score the model guessed. A facet with no previous revision to
 * inherit from is floored at `UNSUPPORTED_FACET_SCORE`.
 *
 * Runs on a freshly measured half, before attribution. Attribution can also strip every quotation
 * from a facet that measured some; that case is carried over after attribution by
 * `carryOverUnattributedFacets`.
 */
const carryOverUnsupportedFacets = (
  fresh: MeasuredFacet[],
  previous: null | UserPersonalityDocument,
): {
  carried: PersonalityBigFiveFacet[];
  facets: MeasuredFacet[];
  floored: PersonalityBigFiveFacet[];
} => {
  const byFacet = new Map(
    (previous?.bigFive.facets ?? []).map((facet) => [facet.facet, facet] as const),
  );
  const carried: PersonalityBigFiveFacet[] = [];
  const floored: PersonalityBigFiveFacet[] = [];

  const facets = fresh.map((item): MeasuredFacet => {
    if (hasEvidenceContent(item.evidence)) return item;

    const prior = byFacet.get(item.facet);
    if (!prior) {
      floored.push(item.facet);
      return { ...item, score: UNSUPPORTED_FACET_SCORE };
    }

    carried.push(item.facet);
    return {
      confidence: prior.confidence,
      evidence: prior.evidence.map((evidenceItem) => ({ ...evidenceItem })),
      facet: item.facet,
      score: prior.score,
    };
  });

  return { carried, facets, floored };
};

/**
 * Applies rule 1 again after attribution: when a facet's quotations were all rejected as not
 * belonging to the user, the score is as unsupported as one the model wrote with no evidence.
 * The previous revision's score and evidence (or the midpoint when there is no previous revision)
 * replace it, and the affected facet is recorded under the `unattributed-evidence` metadata key.
 */
const carryOverUnattributedFacets = (
  attributed: MeasuredFacet[],
  previous: null | UserPersonalityDocument,
  carriedOver: PersonalityFacetCarryOvers,
  unmeasured: PersonalityUnmeasuredFacets,
): MeasuredFacet[] => {
  const byFacet = new Map(
    (previous?.bigFive.facets ?? []).map((facet) => [facet.facet, facet] as const),
  );

  return attributed.map((item): MeasuredFacet => {
    if (hasEvidenceContent(item.evidence)) return item;

    const prior = byFacet.get(item.facet);
    if (!prior) {
      if (!unmeasured.facets.includes(item.facet)) {
        carriedOver['unattributed-evidence'].push(item.facet);
      }
      return { ...item, score: UNSUPPORTED_FACET_SCORE };
    }

    if (!carriedOver['no-evidence'].includes(item.facet)) {
      carriedOver['unattributed-evidence'].push(item.facet);
    }

    return {
      confidence: prior.confidence,
      evidence: prior.evidence.map((evidenceItem) => ({ ...evidenceItem })),
      facet: item.facet,
      score: prior.score,
    };
  });
};

/**
 * Evidence ids the merged measurement may legally cite: this round's ids plus the ids carried
 * verbatim from the previous revision. A carried-over path was validated against its own round
 * when it was written, so its citations stay valid without entering the current round's input.
 */
const measurementAllowedIds = (
  allowed: PersonalityInputIds,
  facets: MeasuredFacet[],
  dimensions: MeasuredDimension[],
): PersonalityInputIds => {
  const messageIds = new Set(allowed.messageIds);
  const sourceIds = new Set(allowed.sourceIds);

  for (const item of [
    ...facets.flatMap((facet) => facet.evidence),
    ...dimensions.flatMap((judgement) => judgement.evidence),
  ]) {
    for (const id of item.messageIds) messageIds.add(id);
    for (const id of item.sourceIds) sourceIds.add(id);
  }

  return { messageIds: [...messageIds], sourceIds: [...sourceIds] };
};

/** Placeholder required by the document schema while the attribution filter runs before call C. */
const ATTRIBUTION_PROBE_CONCLUSION = 'Pending conclusion.';

/**
 * Applies the same user-attribution filter the stored contract enforces and returns the
 * measurements that survived it. A placeholder conclusion lets the filter run before call C, so a
 * path with no attributed evidence is detected before the conclusion request is spent.
 *
 * The probe resolves the type exactly as the final document will: the stored contract requires the
 * four letters to be the ones the dimension judgements report, so the previous revision and its
 * pending candidates have to be supplied here too.
 */
const attributeMeasurements = (
  facets: MeasuredFacet[],
  dimensions: MeasuredDimension[],
  allowedIds: PersonalityInputIds,
  previous: null | UserPersonalityDocument,
  previousPending: PersonalityDimensionPending,
  previousConfirmation: PersonalityConfirmation,
): { dimensions: MeasuredDimension[]; facets: MeasuredFacet[] } => {
  const probe = buildDocumentBase(facets, dimensions, previous, previousPending, {
    confirmation: previousConfirmation,
    keepProbeEvidence: true,
  });
  const document = parseUserPersonalityDocument(
    normalizePersonalityDocument({
      ...probe.document,
      conclusion: ATTRIBUTION_PROBE_CONCLUSION,
    }),
    allowedIds,
  );

  return {
    facets: document.bigFive.facets.map(({ confidence, evidence, facet, score }) => ({
      confidence,
      evidence,
      facet,
      score,
    })),
    // The probe resolves the type so the document can be parsed, but its judgements carry stored
    // letters. The resolution must run on THIS round's reported leans, so return the originals with
    // only their quotations replaced by the attribution-filtered ones. A dimension that lost all
    // its quotations is no longer a clear determination, matching the stored-document contract.
    dimensions: dimensions.map((judgement) => {
      const evidence =
        document.mbti.dimensions.find((item) => item.dimension === judgement.dimension)?.evidence ??
        [];
      return {
        ...judgement,
        clarity: evidence.length === 0 ? ('undetermined' as const) : judgement.clarity,
        evidence,
      };
    }),
  };
};

/** Names of the measurement paths that carry no user-attributed evidence after filtering. */
const emptyEvidencePaths = (
  facets: MeasuredFacet[],
  dimensions: MeasuredDimension[],
): Array<'bigFive' | 'mbti'> => {
  const empty: Array<'bigFive' | 'mbti'> = [];
  if (!facets.some((facet) => hasEvidenceContent(facet.evidence))) empty.push('bigFive');
  if (!dimensions.some((judgement) => hasEvidenceContent(judgement.evidence))) empty.push('mbti');
  return empty;
};

/**
 * Aggregates the merged measurements in code. Aspect, domain and level are never read from a model
 * response, and the four-letter type is the one `resolveTypeFromDimensions` assembles from this
 * round's judgements; nothing is derived from an eight-function score.
 */
const buildDocumentBase = (
  facets: MeasuredFacet[],
  dimensions: MeasuredDimension[],
  previous: null | UserPersonalityDocument,
  previousPending: PersonalityDimensionPending,
  options: {
    confirmation?: PersonalityConfirmation;
    keepProbeEvidence?: boolean;
  } = {},
): {
  confirmation: PersonalityConfirmation;
  document: PersonalityDocumentBase;
  insufficientDimensions: boolean;
  pending: PersonalityDimensionPending;
  typeSwitch: null | PersonalityDimensionSwitch;
  warnings: string[];
} => {
  const derived = computeDerivedValues(facets);
  const resolution = resolveTypeFromDimensions({
    dimensions,
    previous: previous
      ? {
          confirmation: options.confirmation ?? {},
          dimensions: previous.mbti.dimensions ?? [],
          pending: previousPending,
          type: previous.mbti.type,
        }
      : null,
  });

  if (!isPersonalityMbtiTypeWithUnknowns(resolution.type)) {
    throw new Error(`Resolved MBTI type ${resolution.type} is not a storable four-letter type.`);
  }

  const byDimension = new Map(dimensions.map((judgement) => [judgement.dimension, judgement]));
  const resolvedDimensions: UserPersonalityDimensionJudgement[] = resolution.dimensions.map(
    (judgement) => {
      const reported = byDimension.get(judgement.dimension);
      // A letter held against this round's report is not supported by that report, so the stored
      // judgement keeps no quotation. The attribution probe is the exception: it must see this
      // round's quotations even for held letters, otherwise a four-dimension clear flip looks like
      // a round with no evidence at all and its pending candidates are discarded.
      const evidence =
        reported && (options.keepProbeEvidence || reported.lean === judgement.lean)
          ? reported.evidence
          : [];

      return {
        clarity: judgement.clarity,
        clearRounds: judgement.clearRounds,
        dimension: judgement.dimension,
        evidence,
        lastChangedVersion: judgement.lastChangedVersion ?? null,
        lean: judgement.lean,
        strength: judgement.strength,
      };
    },
  );

  return {
    confirmation: resolution.confirmation,
    document: {
      bigFive: { aspects: derived.aspects, domains: derived.domains, facets },
      documentVersion: 3,
      mbti: { dimensions: resolvedDimensions, type: resolution.type as PersonalityMbtiType },
    },
    insufficientDimensions: resolution.insufficientDimensions,
    pending: resolution.pending,
    typeSwitch: resolution.typeSwitch,
    warnings: resolution.warnings,
  };
};

/**
 * Names the items rule 1 touched, for the stored round's reasoning: the ones inherited from the
 * previous revision and the ones nothing measured, which sat at the unsupported floor.
 */
const describeCarriedOver = (
  carriedOver: PersonalityFacetCarryOvers,
  unmeasured: PersonalityUnmeasuredFacets,
): string => {
  const describe = ({ facets }: PersonalityItemNames): string | null =>
    facets.length > 0 ? `Big Five facets ${facets.join(', ')}` : null;

  const noEvidence = describe({ facets: carriedOver['no-evidence'] });
  const unattributed = describe({ facets: carriedOver['unattributed-evidence'] });
  const floored = describe(unmeasured);
  const sentences = [
    noEvidence
      ? `Carried over from the previous revision because this round scored them without evidence: ${noEvidence}.`
      : null,
    unattributed
      ? `Carried over from the previous revision because attribution removed all their evidence: ${unattributed}.`
      : null,
    floored
      ? `Neither this round nor the previous revision measured ${floored}, so they stay at the unsupported facet floor (50).`
      : null,
  ].filter(Boolean);

  return sentences.length > 0
    ? sentences.join(' ')
    : 'Every scored item carries evidence from this round.';
};

const toConclusionInput = (document: PersonalityDocumentBase): PersonalityConclusionInput => ({
  bigFive: {
    aspects: document.bigFive.aspects,
    domains: document.bigFive.domains,
    facets: document.bigFive.facets.map((facet) => ({
      confidence: facet.confidence,
      evidence: facet.evidence.map(({ quote, rationale, traitRef }) => ({
        quote,
        rationale,
        traitRef,
      })),
      facet: facet.facet,
      score: facet.score,
    })),
  },
  mbti: {
    dimensions: document.mbti.dimensions.map((judgement) => ({
      clarity: judgement.clarity,
      dimension: judgement.dimension,
      evidence: judgement.evidence.map(({ quote, rationale, traitRef }) => ({
        quote,
        rationale,
        traitRef,
      })),
      lean: judgement.lean,
    })),
    type: document.mbti.type,
  },
});

/**
 * v3 personality extraction.
 *
 * Call A measures the 30 Big Five facets and call B judges the four MBTI dichotomies; they run in
 * parallel. Each path is validated on arrival and only adopted when it passes; a failed path falls
 * back to the previous document, while two failed paths abort the round. After the merge,
 * `computeDerivedValues` supplies the Big Five aggregates, `resolveTypeFromDimensions` assembles
 * the type from the four judgements, and call C writes the conclusion from that merged structure
 * alone, never from the original conversation.
 */
export class PersonalityExtractor extends BaseMemoryExtractor<
  PersonalityExtractionOutcome,
  PersonalityExtractorTemplateProps,
  PersonalityExtractorOptions
> {
  private readonly conclusionModel: string;
  private readonly conclusionRuntime: ModelRuntime;
  /** Calls A and B: the measurement model and runtime the round was constructed with. */
  private readonly measurementTarget: { model: string; runtime: ModelRuntime };

  constructor(config: PersonalityExtractorConfig) {
    super(config);
    this.measurementTarget = { model: config.model, runtime: config.modelRuntime };
    this.conclusionModel = config.conclusionModel || config.model;
    this.conclusionRuntime = config.conclusionModelRuntime ?? config.modelRuntime;
  }

  protected getPrompt(): string {
    return personalityPrompt;
  }

  protected getPromptName(): string {
    return 'layer-personality';
  }

  protected getResultSchema() {
    return undefined;
  }

  protected getSchema() {
    return undefined;
  }

  protected getTemplateProps(options: PersonalityExtractorOptions) {
    return {
      availableCategories: options.availableCategories,
      language: options.language,
      recentMessages: options.recentMessages?.trim() || 'No recent messages provided.',
      retrievedContext: options.retrievedContexts?.join('\n\n') || 'No similar memories retrieved.',
      retrievedIdentitiesContext:
        options.retrievedIdentitiesContext?.trim() || 'No identity memories retrieved.',
      sessionDate: options.sessionDate,
      topK: options.topK,
      username: options.username,
    };
  }

  buildUserPrompt(_options: PersonalityExtractorOptions): string {
    return this.buildTaskPrompt(
      'personality',
      'Return empty evidence arrays when no real material supports an item.',
    );
  }

  private async callModel(
    messages: Array<{ content: string; role: 'system' | 'user' }>,
    options: PersonalityExtractorOptions,
    schema: ReturnType<typeof buildGenerateObjectSchema>,
    target: { model: string; runtime: ModelRuntime },
  ): Promise<unknown> {
    return target.runtime.generateObject(
      {
        messages,
        model: target.model,
        schema,
        tools: undefined,
      },
      {
        metadata: {
          ...(options.parentMemoryTraceKey
            ? { parent_memory_trace_key: options.parentMemoryTraceKey }
            : {}),
          ...(options.taskId ? { taskId: options.taskId } : {}),
          ...(options.topicId ? { topicId: options.topicId } : {}),
          trigger: RequestTrigger.Memory,
        },
      },
    );
  }

  private measurementMessages(
    options: PersonalityV3ExtractorOptions,
    userPrompt: string,
  ): Array<{ content: string; role: 'system' | 'user' }> {
    const systemPrompt = renderPlaceholderTemplate(
      this.promptTemplate || personalityPrompt,
      this.getTemplateProps(options),
    );

    return [
      { content: systemPrompt, role: 'system' as const },
      ...((options.additionalMessages || []) as Array<{
        content: string;
        role: 'system' | 'user';
      }>),
      { content: userPrompt, role: 'user' as const },
    ];
  }

  private async measureBigFive(
    options: PersonalityExtractorOptions,
    previous: null | UserPersonalityDocument,
    allowed: PersonalityInputIds,
  ): Promise<MeasurementOutcome<BigFiveStep>> {
    try {
      const messages = this.measurementMessages(options, buildPersonalityBigFivePrompt(previous));
      const raw = await this.callModel(
        messages,
        options,
        bigFiveGenerateObjectSchema,
        this.measurementTarget,
      );
      const parsed = parseModelOutput(bigFiveStepSchema, raw, this.agent, this.model);

      return { data: validateBigFiveMeasurement(parsed, allowed), ok: true };
    } catch (error) {
      return { ok: false, reason: errorMessage(error) };
    }
  }

  private async measureDimensions(
    options: PersonalityExtractorOptions,
    previous: null | UserPersonalityDocument,
    allowed: PersonalityInputIds,
  ): Promise<MeasurementOutcome<DimensionsStep>> {
    try {
      const messages = this.measurementMessages(options, buildPersonalityMbtiPrompt(previous));
      const raw = await this.callModel(
        messages,
        options,
        dimensionsGenerateObjectSchema,
        this.measurementTarget,
      );
      const parsed = parseModelOutput(dimensionsStepSchema, raw, this.agent, this.model);

      return { data: validateDimensionMeasurement(parsed, allowed), ok: true };
    } catch (error) {
      return { ok: false, reason: errorMessage(error) };
    }
  }

  private conclusionMessages(
    document: PersonalityDocumentBase,
    options: PersonalityExtractorOptions,
  ): Array<{ content: string; role: 'system' | 'user' }> {
    // Deliberately excludes additionalMessages and every material field: call C reads the merged
    // measurement only.
    const systemPrompt = renderPlaceholderTemplate(
      personalityConclusionPrompt,
      this.getTemplateProps(options),
    );

    return [
      { content: systemPrompt, role: 'system' as const },
      {
        content: buildPersonalityConclusionPrompt(toConclusionInput(document)),
        role: 'user' as const,
      },
    ];
  }

  private async requestConclusion(
    messages: Array<{ content: string; role: 'system' | 'user' }>,
    options: PersonalityExtractorOptions,
  ): Promise<string> {
    const raw = await this.callModel(messages, options, conclusionGenerateObjectSchema, {
      model: this.conclusionModel,
      runtime: this.conclusionRuntime,
    });
    const parsed: ConclusionStep = parseModelOutput(
      conclusionStepSchema,
      raw,
      this.agent,
      this.conclusionModel,
    );
    const conclusion = parsed.conclusion.trim();

    if (!conclusion) throw new Error('Personality conclusion was empty.');

    return conclusion;
  }

  private async conclude(
    document: PersonalityDocumentBase,
    options: PersonalityExtractorOptions,
  ): Promise<string> {
    const messages = this.conclusionMessages(document, options);
    return this.requestConclusion(messages, options);
  }

  /**
   * Strongly typed entry for one v3 extraction round. Callers pass the material and the previous
   * document explicitly instead of binding or narrowing the generic base extractor API.
   */
  async extract(options: PersonalityExtractionRequest): Promise<PersonalityExtractionOutcome> {
    return this.structuredCall(options);
  }

  /**
   * Runs A and B in parallel, falls back per path, derives every aggregate, then asks call C for
   * the conclusion. Both measurement paths failing aborts the round; a half document is never
   * returned.
   */
  async structuredCall(
    options?: PersonalityV3ExtractorOptions,
  ): Promise<PersonalityExtractionOutcome> {
    const {
      material,
      previousConfirmation = {},
      previousPending,
      previousProfile,
      ...flat
    } = options ?? {};
    const resolved: PersonalityExtractorOptions = { ...material, ...flat };
    const pending = previousPending ?? {};
    await this.ensurePromptTemplate();

    const allowed: PersonalityInputIds = {
      messageIds: resolved.messageIds ?? [],
      sourceIds: resolved.sourceIds ?? [],
    };
    const previous = previousProfile ?? null;

    const [bigFive, mbti] = await Promise.all([
      this.measureBigFive(resolved, previous, allowed),
      this.measureDimensions(resolved, previous, allowed),
    ]);

    const failureNotes = [
      bigFive.ok ? null : `Big Five measurement rejected: ${bigFive.reason}`,
      mbti.ok ? null : `MBTI measurement rejected: ${mbti.reason}`,
    ].filter(Boolean);

    // A round in which both model measurements failed has nothing fresh to contribute; carrying
    // both halves over would return the previous profile as if it were a new observation.
    if (!bigFive.ok && !mbti.ok) {
      throw new Error(`Personality extraction aborted: ${failureNotes.join('; ')}`);
    }

    const carriedOver: PersonalityFacetCarryOvers = {
      'no-evidence': [],
      'unattributed-evidence': [],
    };
    const unmeasured: PersonalityUnmeasuredFacets = { facets: [] };

    let facets: MeasuredFacet[] | null;
    if (bigFive.ok) {
      const measured = carryOverUnsupportedFacets(
        freshFacets(bigFive.data, resolved.sessionDate),
        previous,
      );
      facets = measured.facets;
      carriedOver['no-evidence'] = measured.carried;
      if (!previous) unmeasured.facets = measured.floored;
    } else {
      facets = previous ? carriedFacets(previous) : null;
    }

    let dimensions: MeasuredDimension[] | null;
    if (mbti.ok) {
      dimensions = freshDimensions(mbti.data, resolved.sessionDate);
    } else {
      dimensions = previous ? carriedDimensions(previous) : null;
    }

    if (!facets || !dimensions) {
      throw new Error(`Personality extraction aborted: ${failureNotes.join('; ')}`);
    }

    const sources: PersonalityExtractionSources = {
      bigFive: bigFive.ok ? 'fresh' : 'carried-over',
      mbti: mbti.ok ? 'fresh' : 'carried-over',
    };

    let attributed = attributeMeasurements(
      facets,
      dimensions,
      measurementAllowedIds(allowed, facets, dimensions),
      previous,
      pending,
      previousConfirmation,
    );
    let emptyPaths = emptyEvidencePaths(attributed.facets, attributed.dimensions);

    if (emptyPaths.length > 0) {
      let recovered = false;
      for (const path of emptyPaths) {
        if (path === 'bigFive' && sources.bigFive === 'fresh' && previous) {
          facets = carriedFacets(previous);
          sources.bigFive = 'carried-over';
          // The whole half now comes from the previous revision; `sources` already says so.
          carriedOver['no-evidence'] = [];
          carriedOver['unattributed-evidence'] = [];
          unmeasured.facets = [];
          recovered = true;
        }
        if (path === 'mbti' && sources.mbti === 'fresh' && previous) {
          // A dimension half with no attributed quotation carries the previous judgements instead.
          dimensions = carriedDimensions(previous);
          sources.mbti = 'carried-over';
          recovered = true;
        }
      }

      if (!recovered) {
        throw new Error(
          `Personality extraction aborted: no user-attributed evidence for ${emptyPaths.join(' and ')}.`,
        );
      }

      attributed = attributeMeasurements(
        facets,
        dimensions,
        measurementAllowedIds(allowed, facets, dimensions),
        previous,
        pending,
        previousConfirmation,
      );
      emptyPaths = emptyEvidencePaths(attributed.facets, attributed.dimensions);
      if (emptyPaths.length > 0) {
        throw new Error(
          `Personality extraction aborted: no user-attributed evidence for ${emptyPaths.join(' and ')} ` +
            'even after falling back to the previous revision.',
        );
      }
    }

    attributed.facets = carryOverUnattributedFacets(
      attributed.facets,
      previous,
      carriedOver,
      unmeasured,
    );

    const {
      confirmation: nextConfirmation,
      document: documentBase,
      insufficientDimensions,
      pending: nextPending,
      typeSwitch,
      warnings: trendWarnings,
    } = buildDocumentBase(attributed.facets, attributed.dimensions, previous, pending, {
      confirmation: previousConfirmation,
    });
    const conclusion = await this.conclude(documentBase, resolved);
    const document = parseUserPersonalityDocument(
      normalizePersonalityDocument({ ...documentBase, conclusion }),
      measurementAllowedIds(allowed, attributed.facets, attributed.dimensions),
    );

    const reasoning = [
      `Big Five ${sources.bigFive}; MBTI ${sources.mbti}.`,
      describeCarriedOver(carriedOver, unmeasured),
      typeSwitch?.reason ??
        (previous
          ? `Kept ${document.mbti.type}: no dimension letter moved this round.`
          : `No previous revision exists, so ${document.mbti.type} is assembled from this round's four dimension judgements alone.`),
      `Assembled ${document.mbti.type} from the four dimension judgements; derived aspects, domains and level bands from the 30 facet scores.`,
      ...failureNotes,
    ].join(' ');

    return {
      carriedOver,
      confirmation: nextConfirmation,
      dimensions: document.mbti.dimensions.map(({ clarity, dimension, lean }) => ({
        clarity,
        dimension,
        lean,
      })),
      document,
      insufficientDimensions,
      pending: nextPending,
      reasoning,
      sources,
      typeSwitch,
      unmeasured,
      warnings: trendWarnings,
    };
  }
}
