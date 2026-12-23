import { renderPlaceholderTemplate } from '@lobechat/context-engine';
import type { ModelRuntime } from '@lobechat/model-runtime';
import type {
  PersonalityConfirmation,
  PersonalityCoverageLevel,
  PersonalityDimensionClarity,
  PersonalityDimensionKey,
  PersonalityDimensionTrend,
  PersonalityEvidenceLedger,
  PersonalityFacetTier,
  PersonalityLedgerWindowFailure,
  PersonalityMbtiType,
  UserPersonalityDimensionJudgement,
  UserPersonalityDocument,
  UserPersonalityEvidence,
} from '@lobechat/types';
import {
  normalizePersonalityDocument,
  PERSONALITY_DIMENSION_KEYS,
  PERSONALITY_DIMENSION_POLES,
  PERSONALITY_INDICATOR_SET_VERSION,
  PERSONALITY_UNDETERMINED_LEAN,
  RequestTrigger,
} from '@lobechat/types';

import {
  type ConclusionRecovery,
  EmptyConclusionError,
  type PersonalityConclusionRecoveryConfig,
  resolveConclusionRecovery,
  withConclusionRecovery,
} from '../personality/conclusionRecovery';
import { deriveFacetObservations } from '../personality/derive';
import {
  appendLedgerWindow,
  buildLedgerWindow,
  checkIndicatorCoverage,
  emptyPersonalityEvidenceLedger,
  isIndicatorCoverageComplete,
  isLedgerVersionCompatible,
  recordWindowFailure,
} from '../personality/ledger';
import {
  buildWindowFailure,
  describeCoverage,
  type IndicatorDraft,
  type IndicatorMeasurementOutcome,
  mergeMissingIndicatorDrafts,
  type PersonalityIndicatorRoundSummary,
  type WindowJudgementResult,
} from '../personality/windowJudgement';
import {
  buildPersonalityWindows,
  formatPersonalityWindowMaterial,
  type PersonalityMaterialMessage,
  type PersonalityWindow,
} from '../personality/windows';
import {
  buildPersonalityConclusionPrompt,
  buildPersonalityIndicatorPrompt,
  buildPersonalityMbtiPrompt,
  type PersonalityConclusionFacet,
  type PersonalityConclusionInput,
  personalityConclusionPrompt,
  personalityPrompt,
} from '../prompts/layers/personality';
import {
  type ConclusionStep,
  conclusionStepSchema,
  type DimensionsStep,
  dimensionsStepSchema,
  isPersonalityMbtiTypeWithUnknowns,
  parseUserPersonalityDocument,
  type PersonalityInputIds,
} from '../schemas/personality';
import {
  type IndicatorJudgementStep,
  indicatorJudgementStepSchema,
  toIndicatorJudgementDrafts,
} from '../schemas/personalityIndicators';
import {
  dimensionsFromLegacyType,
  type PersonalityDimensionPending,
  type PersonalityDimensionSwitch,
  resolveTypeFromDimensions,
} from '../schemas/personalityStack';
import type { PersonalityExtractorOptions, PersonalityExtractorTemplateProps } from '../types';
import { buildGenerateObjectSchema } from '../utils/zod';
import { BaseMemoryExtractor, type BaseMemoryExtractorConfig, parseModelOutput } from './base';

export { PERSONALITY_CONCLUSION_RECOVERY } from '../personality/conclusionRecovery';
export type { PersonalityIndicatorRoundSummary } from '../personality/windowJudgement';

const indicatorGenerateObjectSchema = buildGenerateObjectSchema(indicatorJudgementStepSchema, {
  description: `Call A four-value indicator judgements (${PERSONALITY_INDICATOR_SET_VERSION})`,
  name: 'personality_indicators',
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

type MeasurementEvidence = DimensionsStep['dimensions'][number]['evidence'][number];

export type PersonalityExtractionSource = 'carried-over' | 'fresh';

export interface PersonalityExtractionSources {
  bigFive: PersonalityExtractionSource;
  mbti: PersonalityExtractionSource;
}

/** How many quotations one facet hands to call C; the conclusion reads patterns, not evidence lists. */
const CONCLUSION_QUOTES_PER_FACET = 3;

/**
 * How a window whose answer did not cover the indicator set is retried.
 *
 * The retry is targeted: it asks only for the indicators still missing, so a window that answered 99
 * of 100 does not pay for a second full pass. `retries: 0` (or `enabled: false`) turns it off. The
 * override is `PersonalityExtractorConfig.indicatorWindowRecovery`; the defaults are the values the
 * LOBE-569 measurement prescribed.
 */
export const PERSONALITY_INDICATOR_WINDOW_RECOVERY = {
  enabled: true,
  retries: 1,
} as const;

export interface PersonalityExtractionOutcome {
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
  /**
   * How this round's window judgements ended: successful windows, rejected windows and their
   * reasons. A rejected window is never in `ledger.windows` and never an `n/a` judgement.
   */
  indicatorWindows: PersonalityIndicatorRoundSummary;
  /** `true` when at least three dimensions stayed `X`; the service must not persist such a round. */
  insufficientDimensions: boolean;
  /**
   * This round's evidence ledger: the previous one plus the windows judged now. It holds
   * judgements and counts only — every reading is derived from it, and nothing derived is stored.
   */
  ledger: PersonalityEvidenceLedger;
  /** Candidates a differing letter still needs a second clear round for, keyed by dimension. */
  pending: PersonalityDimensionPending;
  reasoning: string;
  sources: PersonalityExtractionSources;
  /** The dimension whose letter moved this round; `null` when no letter moved. */
  typeSwitch: null | PersonalityDimensionSwitch;
  /**
   * Statements the code had to override because they broke the MBTI trend contract: a repeated
   * quotation reported as `stronger`, or `new` over an existing judgement. Logged by the service;
   * never thrown, never silently ignored.
   */
  warnings: string[];
}

/**
 * Extractor config for one round. Calls A (indicator judgement) and B (MBTI dimensions) share
 * `model` / `modelRuntime`; call C (conclusion) may run on its own writer model, defaulting to the
 * measurement pair when no separate runtime is supplied.
 */
export interface PersonalityExtractorConfig extends BaseMemoryExtractorConfig {
  /** Model that writes the conclusion (call C). Falls back to `model`. */
  conclusionModel?: string;
  /** Runtime that serves the conclusion call. Falls back to `modelRuntime`. */
  conclusionModelRuntime?: ModelRuntime;
  /** Overrides `PERSONALITY_CONCLUSION_RECOVERY` (enabled, retries, delaysMs); defaults to two retries. */
  conclusionRecovery?: PersonalityConclusionRecoveryConfig;
  /**
   * Overrides `PERSONALITY_INDICATOR_WINDOW_RECOVERY`: whether a window that omitted indicators is
   * asked again for just those ids, and how many times. Defaults to enabled with one retry.
   */
  indicatorWindowRecovery?: { enabled?: boolean; retries?: number };
}

/** The material fields a round reads. */
export interface PersonalityExtractionMaterial {
  capturedAt?: Date;
  language?: string;
  messageIds?: string[];
  /** Structured messages of this round; they are cut into windows and used to verify quotations. */
  messages?: PersonalityMaterialMessage[];
  recentMessages?: string;
  retrievedContexts?: string[];
  retrievedIdentitiesContext?: string;
  sessionDate?: string;
  sourceIds?: string[];
  topK?: number;
  username?: string;
}

/**
 * Extraction options: either the flat extractor options or one `material` object, plus the previous
 * persisted document and ledger. The service owns the previous revision number and expands
 * `carried-over` into `carried-over:<n>` when it records `metadata.sources`.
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
  /**
   * `metadata.evidenceLedger` of the previous revision. It is the only Big Five state: judgements
   * are appended to it, and every reading is derived from it on demand. A ledger written against
   * another indicator-set version is not extended — the versions are not comparable.
   */
  previousLedger?: null | PersonalityEvidenceLedger;
  /** `metadata.pending` of the previous revision, so a held letter keeps its round count. */
  previousPending?: PersonalityDimensionPending;
  previousProfile?: null | UserPersonalityDocument;
}

/** One named extraction round: the material to read plus the previous persisted revision. */
export interface PersonalityExtractionRequest {
  material: PersonalityExtractionMaterial;
  /**
   * `metadata.confirmation` of `previousProfile`; a dimension is omitted only when the row predates
   * the window, so an empty `counted` list still marks it as tracked.
   */
  previousConfirmation?: PersonalityConfirmation;
  /** `metadata.evidenceLedger` of `previousProfile`; `null` on a row that never wrote one. */
  previousLedger?: null | PersonalityEvidenceLedger;
  /** `metadata.pending` of `previousProfile`; omitted when it carried no candidate. */
  previousPending?: PersonalityDimensionPending;
  previousProfile: null | UserPersonalityDocument;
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
 * Evidence ids the merged measurement may legally cite: this round's ids plus the ids carried
 * verbatim from the previous revision. A carried-over path was validated against its own round
 * when it was written, so its citations stay valid without entering the current round's input.
 */
const dimensionAllowedIds = (
  allowed: PersonalityInputIds,
  dimensions: MeasuredDimension[],
): PersonalityInputIds => {
  const messageIds = new Set(allowed.messageIds);
  const sourceIds = new Set(allowed.sourceIds);

  for (const item of dimensions.flatMap((judgement) => judgement.evidence)) {
    for (const id of item.messageIds) messageIds.add(id);
    for (const id of item.sourceIds) sourceIds.add(id);
  }

  return { messageIds: [...messageIds], sourceIds: [...sourceIds] };
};

/** Placeholder required by the document schema while the attribution filter runs before call C. */
const ATTRIBUTION_PROBE_CONCLUSION = 'Pending conclusion.';

/** One facet's derived observation, flattened into what call C may read. */
const conclusionFacets = (ledger: PersonalityEvidenceLedger): PersonalityConclusionFacet[] => {
  const quotesByFacet = new Map<string, string[]>();
  for (const window of ledger.windows) {
    for (const entry of window.entries) {
      if (entry.code !== 'hit' || !entry.quote) continue;
      const quotes = quotesByFacet.get(entry.facet) ?? [];
      if (quotes.length < CONCLUSION_QUOTES_PER_FACET) quotes.push(entry.quote);
      quotesByFacet.set(entry.facet, quotes);
    }
  }

  return deriveFacetObservations(ledger).map((observation) => ({
    coverage: observation.coverage as PersonalityCoverageLevel,
    facet: observation.facet,
    quotes: quotesByFacet.get(observation.facet) ?? [],
    tier: observation.tier as PersonalityFacetTier,
  }));
};

/**
 * Builds the document half of a round: the MBTI judgements plus an empty Big Five block.
 *
 * The Big Five block is empty on purpose. Its readings now live in the evidence ledger and are
 * derived on every read, so writing `facets` / `domains` / `aspects` again would recreate the
 * stored-score state machine this contract removes. Old documents still carry those fields and are
 * read as they are.
 */
const buildDocumentBase = (params: {
  confirmation?: PersonalityConfirmation;
  dimensions: MeasuredDimension[];
  keepProbeEvidence?: boolean;
  previous: null | UserPersonalityDocument;
  previousPending: PersonalityDimensionPending;
}): {
  confirmation: PersonalityConfirmation;
  document: PersonalityDocumentBase;
  insufficientDimensions: boolean;
  pending: PersonalityDimensionPending;
  typeSwitch: null | PersonalityDimensionSwitch;
  warnings: string[];
} => {
  const resolution = resolveTypeFromDimensions({
    dimensions: params.dimensions,
    previous: params.previous
      ? {
          confirmation: params.confirmation ?? {},
          dimensions: params.previous.mbti.dimensions ?? [],
          pending: params.previousPending,
          type: params.previous.mbti.type,
        }
      : null,
  });

  if (!isPersonalityMbtiTypeWithUnknowns(resolution.type)) {
    throw new Error(`Resolved MBTI type ${resolution.type} is not a storable four-letter type.`);
  }

  const byDimension = new Map(
    params.dimensions.map((judgement) => [judgement.dimension, judgement]),
  );
  const resolvedDimensions: UserPersonalityDimensionJudgement[] = resolution.dimensions.map(
    (judgement) => {
      const reported = byDimension.get(judgement.dimension);
      // A letter held against this round's report is not supported by that report, so the stored
      // judgement keeps no quotation. The attribution probe is the exception: it must see this
      // round's quotations even for held letters, otherwise a four-dimension clear flip looks like
      // a round with no evidence at all and its pending candidates are discarded.
      const evidence =
        reported && (params.keepProbeEvidence || reported.lean === judgement.lean)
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
      bigFive: { aspects: [], domains: [], facets: [] },
      documentVersion: 3,
      mbti: { dimensions: resolvedDimensions, type: resolution.type as PersonalityMbtiType },
    },
    insufficientDimensions: resolution.insufficientDimensions,
    pending: resolution.pending,
    typeSwitch: resolution.typeSwitch,
    warnings: resolution.warnings,
  };
};

const toConclusionInput = (params: {
  dimensions: UserPersonalityDimensionJudgement[];
  ledger: PersonalityEvidenceLedger;
  type: string;
}): PersonalityConclusionInput => ({
  bigFive: { facets: conclusionFacets(params.ledger) },
  mbti: {
    dimensions: params.dimensions.map((judgement) => ({
      clarity: judgement.clarity,
      dimension: judgement.dimension,
      evidence: judgement.evidence.map(({ quote, rationale, traitRef }) => ({
        quote,
        rationale,
        traitRef,
      })),
      lean: judgement.lean,
    })),
    type: params.type,
  },
});

/**
 * Applies the same user-attribution filter the stored contract enforces to the MBTI judgements and
 * returns the ones that survived it. A placeholder conclusion lets the filter run before call C, so
 * a dimension half with no attributed evidence is detected before the conclusion request is spent.
 */
const attributeDimensions = (params: {
  allowedIds: PersonalityInputIds;
  dimensions: MeasuredDimension[];
  previous: null | UserPersonalityDocument;
  previousConfirmation: PersonalityConfirmation;
  previousPending: PersonalityDimensionPending;
}): MeasuredDimension[] => {
  const probe = buildDocumentBase({
    confirmation: params.previousConfirmation,
    dimensions: params.dimensions,
    keepProbeEvidence: true,
    previous: params.previous,
    previousPending: params.previousPending,
  });
  const document = parseUserPersonalityDocument(
    normalizePersonalityDocument({
      ...probe.document,
      conclusion: ATTRIBUTION_PROBE_CONCLUSION,
    }),
    params.allowedIds,
  );

  // The probe resolves the type so the document can be parsed, but its judgements carry stored
  // letters. The resolution must run on THIS round's reported leans, so return the originals with
  // only their quotations replaced by the attribution-filtered ones. A dimension that lost all
  // its quotations is no longer a clear determination, matching the stored-document contract.
  return params.dimensions.map((judgement) => {
    const evidence =
      document.mbti.dimensions.find((item) => item.dimension === judgement.dimension)?.evidence ??
      [];

    return {
      ...judgement,
      clarity: evidence.length === 0 ? ('undetermined' as const) : judgement.clarity,
      evidence,
    };
  });
};

/**
 * v4 personality extraction.
 *
 * Call A judges the fixed behavioural indicator set per message window and appends the judgements to
 * an evidence ledger; call B judges the four MBTI dichotomies. Each path is validated on arrival and
 * only adopted when it passes, so a failed half falls back to the previous revision while the other
 * half still lands. Call C writes the conclusion from the derived observation alone — never from the
 * conversation and never from a number.
 */
export class PersonalityExtractor extends BaseMemoryExtractor<
  PersonalityExtractionOutcome,
  PersonalityExtractorTemplateProps,
  PersonalityExtractorOptions
> {
  private readonly conclusionModel: string;
  private readonly conclusionRuntime: ModelRuntime;
  /** Bounded in-place retries for a failed conclusion call; see `PERSONALITY_CONCLUSION_RECOVERY`. */
  private readonly conclusionRecovery: ConclusionRecovery;
  /** Calls A and B: the measurement model and runtime the round was constructed with. */
  private readonly measurementTarget: { model: string; runtime: ModelRuntime };
  /** Targeted retries for a window whose answer omitted indicators; see the exported default. */
  private readonly windowRecovery: { enabled: boolean; retries: number };

  constructor(config: PersonalityExtractorConfig) {
    super(config);
    this.measurementTarget = { model: config.model, runtime: config.modelRuntime };
    this.conclusionModel = config.conclusionModel || config.model;
    this.conclusionRuntime = config.conclusionModelRuntime ?? config.modelRuntime;
    this.conclusionRecovery = resolveConclusionRecovery(config.conclusionRecovery);
    this.windowRecovery = {
      enabled:
        config.indicatorWindowRecovery?.enabled ?? PERSONALITY_INDICATOR_WINDOW_RECOVERY.enabled,
      retries: Math.max(
        0,
        Math.floor(
          config.indicatorWindowRecovery?.retries ?? PERSONALITY_INDICATOR_WINDOW_RECOVERY.retries,
        ),
      ),
    };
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
      'Return one judgement per behavioural indicator; never return a score.',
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
    options: PersonalityExtractorOptions,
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

  /**
   * Judges every indicator of one window (or only the missing ones on a targeted retry). Throws
   * when the call fails or the answer does not parse; the caller turns that into a failure record.
   */
  private async judgeWindow(
    window: PersonalityWindow,
    options: PersonalityExtractorOptions,
    missingIndicatorIds?: readonly string[],
  ): Promise<IndicatorDraft[]> {
    const messages = this.measurementMessages(
      options,
      buildPersonalityIndicatorPrompt({
        material: formatPersonalityWindowMaterial(window.messages),
        ...(missingIndicatorIds ? { missingIndicatorIds } : {}),
        windowId: window.windowId,
      }),
    );
    const raw = await this.callModel(
      messages,
      options,
      indicatorGenerateObjectSchema,
      this.measurementTarget,
    );
    const parsed: IndicatorJudgementStep = parseModelOutput(
      indicatorJudgementStepSchema,
      raw,
      this.agent,
      this.model,
    );

    return toIndicatorJudgementDrafts(parsed);
  }

  /**
   * Judges one window and retries only the indicators a first answer omitted.
   *
   * Failure is contained here on purpose: a malformed answer becomes a
   * `PersonalityLedgerWindowFailure` with the ids that proved it, never an exception out of the
   * loop, so one broken window cannot discard the other windows' judgements. A duplicate or unknown
   * id is not retried — a retry asks only for missing ids, which cannot repair a set that named an
   * indicator twice.
   */
  private async judgeWindowWithRecovery(params: {
    collectedAt: string;
    options: PersonalityExtractorOptions;
    window: PersonalityWindow;
  }): Promise<WindowJudgementResult> {
    const { collectedAt, options, window } = params;
    let attempts = 0;
    let drafts: IndicatorDraft[];

    try {
      attempts += 1;
      drafts = await this.judgeWindow(window, options);
    } catch (error) {
      return {
        failure: buildWindowFailure({
          collectedAt,
          reason: errorMessage(error),
          windowId: window.windowId,
        }),
      };
    }

    let coverage = checkIndicatorCoverage(drafts);
    for (
      let retries = 0;
      this.windowRecovery.enabled &&
      retries < this.windowRecovery.retries &&
      coverage.missing.length > 0 &&
      coverage.duplicates.length === 0 &&
      coverage.unknown.length === 0;
      retries += 1
    ) {
      const requested = coverage.missing;
      try {
        attempts += 1;
        const topUp = await this.judgeWindow(window, options, requested);
        drafts = mergeMissingIndicatorDrafts(drafts, topUp);
      } catch (error) {
        return {
          failure: buildWindowFailure({
            collectedAt,
            coverage,
            reason: `targeted retry for [${requested.join(', ')}] failed: ${errorMessage(error)}`,
            windowId: window.windowId,
          }),
        };
      }
      coverage = checkIndicatorCoverage(drafts);
    }

    if (!isIndicatorCoverageComplete(coverage)) {
      return {
        failure: buildWindowFailure({
          collectedAt,
          coverage,
          reason: describeCoverage(window.windowId, coverage, attempts),
          windowId: window.windowId,
        }),
      };
    }

    return { drafts, window };
  }

  private async measureIndicators(params: {
    material: PersonalityExtractionMaterial;
    options: PersonalityExtractorOptions;
    previousLedger: null | undefined | PersonalityEvidenceLedger;
  }): Promise<IndicatorMeasurementOutcome> {
    const messages = params.material.messages ?? [];
    const collectedAt = (params.material.capturedAt ?? new Date()).toISOString();
    const base = isLedgerVersionCompatible(params.previousLedger)
      ? (params.previousLedger as PersonalityEvidenceLedger)
      : emptyPersonalityEvidenceLedger();
    const rejected = (reason: string): IndicatorMeasurementOutcome => ({
      data: {
        ledger: base,
        summary: { failed: [], status: 'failed', succeeded: 0, total: 0 },
      },
      ok: false,
      reason,
    });

    if (messages.length === 0) {
      return rejected('material carries no structured messages, so no quotation can be verified');
    }

    let windows: PersonalityWindow[];
    try {
      windows = buildPersonalityWindows(messages);
    } catch (error) {
      return rejected(errorMessage(error));
    }

    let ledger = base;
    const failed: PersonalityLedgerWindowFailure[] = [];
    let succeeded = 0;

    // Each window is isolated: a rejected judgement, or a ledger build that still fails after the
    // coverage check, records that one window and leaves every other window's ledger intact.
    for (const window of windows) {
      const judged = await this.judgeWindowWithRecovery({
        collectedAt,
        options: params.options,
        window,
      });

      if ('failure' in judged) {
        failed.push(judged.failure);
        continue;
      }

      try {
        const ledgerWindow = buildLedgerWindow({
          coderId: this.model,
          collectedAt,
          drafts: judged.drafts,
          roundMessages: messages,
          window,
        });
        ledger = appendLedgerWindow(ledger, ledgerWindow);
        succeeded += 1;
      } catch (error) {
        failed.push(
          buildWindowFailure({
            collectedAt,
            reason: errorMessage(error),
            windowId: window.windowId,
          }),
        );
      }
    }

    // Rejection records are audit metadata only: a failed window is discarded, never entering the
    // windows list or a denominator, and only the latest failure stays as `lastWindowFailure`.
    const lastFailure = failed.at(-1);
    const measuredLedger = lastFailure ? recordWindowFailure(ledger, lastFailure) : ledger;
    const summary: PersonalityIndicatorRoundSummary = {
      failed,
      status: failed.length === 0 ? 'complete' : succeeded > 0 ? 'partial' : 'failed',
      succeeded,
      total: windows.length,
    };
    if (succeeded === 0) {
      return {
        data: { ledger: measuredLedger, summary },
        ok: false,
        reason: `${summary.failed.length} of ${summary.total} window(s) produced no usable judgement: ${failed
          .map((item) => `${item.windowId} (${item.reason})`)
          .join('; ')}`,
      };
    }

    return { data: { ledger: measuredLedger, summary }, ok: true };
  }

  private async measureDimensions(
    options: PersonalityExtractorOptions,
    material: PersonalityExtractionMaterial,
    previous: null | UserPersonalityDocument,
    allowed: PersonalityInputIds,
  ): Promise<MeasurementOutcome<DimensionsStep>> {
    try {
      const messages = this.measurementMessages(
        options,
        buildPersonalityMbtiPrompt(
          previous,
          material.recentMessages ?? options.recentMessages ?? '',
        ),
      );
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
    input: PersonalityConclusionInput,
    options: PersonalityExtractorOptions,
  ): Array<{ content: string; role: 'system' | 'user' }> {
    // Deliberately excludes additionalMessages and every material field: call C reads the derived
    // observation only.
    const systemPrompt = renderPlaceholderTemplate(
      personalityConclusionPrompt,
      this.getTemplateProps(options),
    );

    return [
      { content: systemPrompt, role: 'system' as const },
      { content: buildPersonalityConclusionPrompt(input), role: 'user' as const },
    ];
  }

  private async conclude(
    input: PersonalityConclusionInput,
    options: PersonalityExtractorOptions,
  ): Promise<string> {
    const messages = this.conclusionMessages(input, options);
    const target = { model: this.conclusionModel, runtime: this.conclusionRuntime };

    return withConclusionRecovery(
      async () => {
        const raw = await this.callModel(messages, options, conclusionGenerateObjectSchema, target);
        const parsed: ConclusionStep = parseModelOutput(
          conclusionStepSchema,
          raw,
          this.agent,
          this.conclusionModel,
        );
        const conclusion = parsed.conclusion.trim();

        if (!conclusion) throw new EmptyConclusionError();

        return conclusion;
      },
      this.conclusionRecovery,
      (attempt, error) => {
        console.warn('[personality-extraction] conclusion call failed; retrying', {
          attempt,
          error: errorMessage(error),
          model: this.conclusionModel,
        });
      },
    );
  }

  /**
   * Strongly typed entry for one extraction round. Callers pass the material, the previous document
   * and the previous ledger explicitly instead of binding or narrowing the generic API.
   */
  async extract(options: PersonalityExtractionRequest): Promise<PersonalityExtractionOutcome> {
    return this.structuredCall(options);
  }

  /**
   * Runs the indicator judgement and the MBTI judgement in parallel, falls back per half, derives
   * the observations, then asks call C for the conclusion. Both halves failing aborts the round; a
   * half document is never returned.
   */
  async structuredCall(
    options?: PersonalityV3ExtractorOptions,
  ): Promise<PersonalityExtractionOutcome> {
    const {
      material,
      previousConfirmation = {},
      previousLedger,
      previousPending,
      previousProfile,
      ...flat
    } = options ?? {};
    const resolved: PersonalityExtractorOptions = { ...material, ...flat };
    const resolvedMaterial: PersonalityExtractionMaterial =
      material ?? (flat as PersonalityExtractionMaterial);
    const pending = previousPending ?? {};
    const previous = previousProfile ?? null;
    await this.ensurePromptTemplate();

    const allowed: PersonalityInputIds = {
      messageIds: resolved.messageIds ?? [],
      sourceIds: resolved.sourceIds ?? [],
    };

    const [bigFive, mbti] = await Promise.all([
      this.measureIndicators({ material: resolvedMaterial, options: resolved, previousLedger }),
      this.measureDimensions(resolved, resolvedMaterial, previous, allowed),
    ]);

    const indicatorWindows = bigFive.data.summary;
    const failureNotes = [
      bigFive.ok ? null : `Big Five indication rejected: ${bigFive.reason}`,
      mbti.ok ? null : `MBTI measurement rejected: ${mbti.reason}`,
    ].filter(Boolean);

    // A round in which both model measurements failed has nothing fresh to contribute; carrying
    // both halves over would return the previous profile as if it were a new observation.
    if (!bigFive.ok && !mbti.ok) {
      throw new Error(`Personality extraction aborted: ${failureNotes.join('; ')}`);
    }

    const sources: PersonalityExtractionSources = {
      bigFive: bigFive.ok ? 'fresh' : 'carried-over',
      mbti: mbti.ok ? 'fresh' : 'carried-over',
    };

    let ledger: PersonalityEvidenceLedger;
    if (bigFive.ok) {
      ledger = bigFive.data.ledger;
    } else {
      if (!previousLedger || !previous) {
        throw new Error(`Personality extraction aborted: ${failureNotes.join('; ')}`);
      }
      // The half carries over; the latest rejected window is still audited as `lastWindowFailure`,
      // and it changes no reading.
      const lastFailure = indicatorWindows.failed.at(-1);
      ledger = lastFailure ? recordWindowFailure(previousLedger, lastFailure) : previousLedger;
    }

    let dimensions: MeasuredDimension[];
    if (mbti.ok) {
      dimensions = freshDimensions(mbti.data, resolved.sessionDate);
    } else {
      if (!previous) throw new Error(`Personality extraction aborted: ${failureNotes.join('; ')}`);
      dimensions = carriedDimensions(previous);
    }

    if (sources.mbti === 'fresh') {
      const attributed = attributeDimensions({
        allowedIds: dimensionAllowedIds(allowed, dimensions),
        dimensions,
        previous,
        previousConfirmation,
        previousPending: pending,
      });
      const hasEvidence = attributed.some((judgement) => judgement.evidence.length > 0);

      if (hasEvidence) {
        dimensions = attributed;
      } else if (previous) {
        // A dimension half with no attributed quotation carries the previous judgements instead.
        dimensions = carriedDimensions(previous);
        sources.mbti = 'carried-over';
      } else {
        throw new Error(
          'Personality extraction aborted: no user-attributed evidence for the MBTI dimensions.',
        );
      }
    }

    const {
      confirmation: nextConfirmation,
      document: documentBase,
      insufficientDimensions,
      pending: nextPending,
      typeSwitch,
      warnings: dimensionWarnings,
    } = buildDocumentBase({
      confirmation: previousConfirmation,
      dimensions,
      previous,
      previousPending: pending,
    });

    const conclusion = await this.conclude(
      toConclusionInput({
        dimensions: documentBase.mbti.dimensions,
        ledger,
        type: documentBase.mbti.type,
      }),
      resolved,
    );
    const document = parseUserPersonalityDocument(
      normalizePersonalityDocument({ ...documentBase, conclusion }),
      dimensionAllowedIds(allowed, dimensions),
    );

    const observed = deriveFacetObservations(ledger).filter((item) => item.n > 0);
    const indicatorLine =
      indicatorWindows.failed.length === 0
        ? `Indicator windows: ${indicatorWindows.succeeded}/${indicatorWindows.total} judged; no window was rejected.`
        : `Indicator windows: ${indicatorWindows.succeeded}/${indicatorWindows.total} judged, ${indicatorWindows.failed.length} rejected and kept out of the ledger (unmeasured, not n/a): ${indicatorWindows.failed
            .map((item) => `${item.windowId} — ${item.reason}`)
            .join(' | ')}.`;
    const reasoning = [
      `Big Five ${sources.bigFive}; MBTI ${sources.mbti}.`,
      indicatorLine,
      `Recorded ${ledger.windows.length} evidence window(s) against ${PERSONALITY_INDICATOR_SET_VERSION}; the ledger holds judgements only, every reading is derived.`,
      `${observed.length} of 30 facets carry at least one effective decision; the rest are "no data", not a midpoint.`,
      typeSwitch?.reason ??
        (previous
          ? `Kept ${document.mbti.type}: no dimension letter moved this round.`
          : `No previous revision exists, so ${document.mbti.type} is assembled from this round's four dimension judgements alone.`),
      ...failureNotes,
    ].join(' ');
    return {
      confirmation: nextConfirmation,
      dimensions: document.mbti.dimensions.map(({ clarity, dimension, lean }) => ({
        clarity,
        dimension,
        lean,
      })),
      document,
      insufficientDimensions,
      ledger,
      pending: nextPending,
      reasoning,
      sources,
      typeSwitch,
      warnings: dimensionWarnings,
      indicatorWindows,
    };
  }
}
