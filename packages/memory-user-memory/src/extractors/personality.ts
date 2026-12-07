import { renderPlaceholderTemplate } from '@lobechat/context-engine';
import type { ModelRuntime } from '@lobechat/model-runtime';
import type {
  PersonalityBigFiveFacet,
  PersonalityCognitiveFunction,
  UserPersonalityDocument,
  UserPersonalityEvidence,
} from '@lobechat/types';
import { RequestTrigger } from '@lobechat/types';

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
  type MbtiStep,
  mbtiStepSchema,
  parseUserPersonalityDocument,
  type PersonalityInputIds,
} from '../schemas/personality';
import type { PersonalityFunctionStrengths } from '../schemas/personalityStack';
import { deriveTypeFromStack } from '../schemas/personalityStack';
import type { PersonalityExtractorOptions, PersonalityExtractorTemplateProps } from '../types';
import { buildGenerateObjectSchema } from '../utils/zod';
import { BaseMemoryExtractor, type BaseMemoryExtractorConfig, parseModelOutput } from './base';

const bigFiveGenerateObjectSchema = buildGenerateObjectSchema(bigFiveStepSchema, {
  name: 'personality_big_five',
  strict: true,
});
const mbtiGenerateObjectSchema = buildGenerateObjectSchema(mbtiStepSchema, {
  name: 'personality_mbti',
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

export interface PersonalityExtractionOutcome {
  document: UserPersonalityDocument;
  reasoning: string;
  sources: PersonalityExtractionSources;
}

/**
 * Extractor config for one v3 round. Calls A (Big Five) and B (cognitive functions) share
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
  previousProfile?: null | UserPersonalityDocument;
}

/** One named v3 extraction round: the material to read plus the previous persisted document. */
export interface PersonalityExtractionRequest {
  material: PersonalityExtractionMaterial;
  previousProfile: null | UserPersonalityDocument;
}

interface MeasuredFacet {
  confidence: number;
  evidence: UserPersonalityEvidence[];
  facet: PersonalityBigFiveFacet;
  score: number;
}

interface MeasuredFunction {
  confidence: number;
  evidence: UserPersonalityEvidence[];
  function: PersonalityCognitiveFunction;
  strength: number;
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

const strengthsFromMeasurement = (step: MbtiStep): PersonalityFunctionStrengths => {
  const strengths: PersonalityFunctionStrengths = {};
  for (const item of step.cognitiveFunctions) strengths[item.function] = item.strength;
  return strengths;
};

/** Rejects an MBTI measurement before merge; the whole B path becomes null on failure. */
export const validateMbtiMeasurement = (step: MbtiStep, allowed: PersonalityInputIds): MbtiStep => {
  const evidence = step.cognitiveFunctions.flatMap((assessment) => assessment.evidence);
  if (evidence.length === 0) {
    throw new Error('MBTI measurement returned no evidence.');
  }

  assertMeasurementEvidence(evidence, allowed, 'MBTI');
  for (const item of step.cognitiveFunctions) {
    assertRange(item.strength, 0, 5, `Cognitive function ${item.function} strength`);
    assertRange(item.confidence, 0, 1, `Cognitive function ${item.function} confidence`);
  }

  // A measurement that cannot produce a legal four-letter type and stack is not adoptable.
  deriveTypeFromStack(strengthsFromMeasurement(step));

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

const freshFunctions = (step: MbtiStep, sessionDate?: string): MeasuredFunction[] =>
  step.cognitiveFunctions.map((assessment) => ({
    confidence: assessment.confidence,
    evidence: toDocumentEvidence(
      assessment.evidence,
      `mbti.cognitiveFunctions.${assessment.function}`,
      sessionDate,
    ),
    function: assessment.function,
    strength: assessment.strength,
  }));

/** Carries the previous document's facets verbatim, evidence included. */
const carriedFacets = (document: UserPersonalityDocument): MeasuredFacet[] =>
  document.bigFive.facets.map((facet) => ({
    confidence: facet.confidence,
    evidence: facet.evidence.map((item) => ({ ...item })),
    facet: facet.facet,
    score: facet.score,
  }));

/** Carries the previous document's measured strengths and evidence, never its label or positions. */
const carriedFunctions = (document: UserPersonalityDocument): MeasuredFunction[] =>
  document.mbti.cognitiveFunctions.map((assessment) => ({
    confidence: assessment.confidence,
    evidence: assessment.evidence.map((item) => ({ ...item })),
    function: assessment.function,
    strength: assessment.strength,
  }));

/**
 * Evidence ids the merged measurement may legally cite: this round's ids plus the ids carried
 * verbatim from the previous revision. A carried-over path was validated against its own round
 * when it was written, so its citations stay valid without entering the current round's input.
 */
const measurementAllowedIds = (
  allowed: PersonalityInputIds,
  facets: MeasuredFacet[],
  functions: MeasuredFunction[],
): PersonalityInputIds => {
  const messageIds = new Set(allowed.messageIds);
  const sourceIds = new Set(allowed.sourceIds);

  for (const item of [
    ...facets.flatMap((facet) => facet.evidence),
    ...functions.flatMap((assessment) => assessment.evidence),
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
 */
const attributeMeasurements = (
  facets: MeasuredFacet[],
  functions: MeasuredFunction[],
  allowedIds: PersonalityInputIds,
): { facets: MeasuredFacet[]; functions: MeasuredFunction[] } => {
  const document = parseUserPersonalityDocument(
    { ...buildDocumentBase(facets, functions), conclusion: ATTRIBUTION_PROBE_CONCLUSION },
    allowedIds,
  );

  return {
    facets: document.bigFive.facets.map(({ confidence, evidence, facet, score }) => ({
      confidence,
      evidence,
      facet,
      score,
    })),
    functions: document.mbti.cognitiveFunctions.map(
      ({ confidence, evidence, function: functionName, strength }) => ({
        confidence,
        evidence,
        function: functionName,
        strength,
      }),
    ),
  };
};

/** Names of the measurement paths that carry no user-attributed evidence after filtering. */
const emptyEvidencePaths = (
  facets: MeasuredFacet[],
  functions: MeasuredFunction[],
): Array<'bigFive' | 'mbti'> => {
  const empty: Array<'bigFive' | 'mbti'> = [];
  if (!facets.some((facet) => facet.evidence.length > 0)) empty.push('bigFive');
  if (!functions.some((assessment) => assessment.evidence.length > 0)) empty.push('mbti');
  return empty;
};

/**
 * Aggregates the merged measurements in code. Aspect, domain, level, type and position are never
 * read from a model response; `computeDerivedValues` is the only source.
 */
const buildDocumentBase = (
  facets: MeasuredFacet[],
  functions: MeasuredFunction[],
): PersonalityDocumentBase => {
  const derived = computeDerivedValues(facets, functions);
  const byFunction = new Map(functions.map((item) => [item.function, item]));

  const cognitiveFunctions = derived.positions.map(({ function: functionName, position }) => {
    const measurement = byFunction.get(functionName);
    if (!measurement) {
      throw new Error(`Derived position references an unmeasured function: ${functionName}.`);
    }

    return {
      confidence: measurement.confidence,
      evidence: measurement.evidence,
      function: functionName,
      position,
      strength: measurement.strength,
    };
  });

  return {
    bigFive: { aspects: derived.aspects, domains: derived.domains, facets },
    mbti: { cognitiveFunctions, type: derived.type },
  };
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
    cognitiveFunctions: document.mbti.cognitiveFunctions.map((assessment) => ({
      confidence: assessment.confidence,
      evidence: assessment.evidence.map(({ quote, rationale, traitRef }) => ({
        quote,
        rationale,
        traitRef,
      })),
      function: assessment.function,
      position: assessment.position,
      strength: assessment.strength,
    })),
    type: document.mbti.type,
  },
});

/**
 * v3 personality extraction.
 *
 * Call A measures the 30 Big Five facets and call B the eight cognitive-function strengths; they
 * run in parallel. Each path is validated on arrival and only adopted when it passes; a failed
 * path falls back to the previous document, while two failed paths abort the round. After the
 * merge, `computeDerivedValues` supplies every aggregate and call C writes the conclusion from
 * that merged structure alone, never from the original conversation.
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

  private async measureMbti(
    options: PersonalityExtractorOptions,
    previous: null | UserPersonalityDocument,
    allowed: PersonalityInputIds,
  ): Promise<MeasurementOutcome<MbtiStep>> {
    try {
      const messages = this.measurementMessages(options, buildPersonalityMbtiPrompt(previous));
      const raw = await this.callModel(
        messages,
        options,
        mbtiGenerateObjectSchema,
        this.measurementTarget,
      );
      const parsed = parseModelOutput(mbtiStepSchema, raw, this.agent, this.model);

      return { data: validateMbtiMeasurement(parsed, allowed), ok: true };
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
    const { material, previousProfile, ...flat } = options ?? {};
    const resolved: PersonalityExtractorOptions = { ...material, ...flat };
    await this.ensurePromptTemplate();

    const allowed: PersonalityInputIds = {
      messageIds: resolved.messageIds ?? [],
      sourceIds: resolved.sourceIds ?? [],
    };
    const previous = previousProfile ?? null;

    const [bigFive, mbti] = await Promise.all([
      this.measureBigFive(resolved, previous, allowed),
      this.measureMbti(resolved, previous, allowed),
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

    let facets = bigFive.ok
      ? freshFacets(bigFive.data, resolved.sessionDate)
      : previous
        ? carriedFacets(previous)
        : null;
    let functions = mbti.ok
      ? freshFunctions(mbti.data, resolved.sessionDate)
      : previous
        ? carriedFunctions(previous)
        : null;

    if (!facets || !functions) {
      throw new Error(`Personality extraction aborted: ${failureNotes.join('; ')}`);
    }

    const sources: PersonalityExtractionSources = {
      bigFive: bigFive.ok ? 'fresh' : 'carried-over',
      mbti: mbti.ok ? 'fresh' : 'carried-over',
    };

    let attributed = attributeMeasurements(
      facets,
      functions,
      measurementAllowedIds(allowed, facets, functions),
    );
    let emptyPaths = emptyEvidencePaths(attributed.facets, attributed.functions);

    if (emptyPaths.length > 0) {
      let recovered = false;
      for (const path of emptyPaths) {
        if (path === 'bigFive' && sources.bigFive === 'fresh' && previous) {
          facets = carriedFacets(previous);
          sources.bigFive = 'carried-over';
          recovered = true;
        }
        if (path === 'mbti' && sources.mbti === 'fresh' && previous) {
          functions = carriedFunctions(previous);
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
        functions,
        measurementAllowedIds(allowed, facets, functions),
      );
      emptyPaths = emptyEvidencePaths(attributed.facets, attributed.functions);
      if (emptyPaths.length > 0) {
        throw new Error(
          `Personality extraction aborted: no user-attributed evidence for ${emptyPaths.join(' and ')} ` +
            'even after falling back to the previous revision.',
        );
      }
    }

    const documentBase = buildDocumentBase(attributed.facets, attributed.functions);
    const conclusion = await this.conclude(documentBase, resolved);
    const document = parseUserPersonalityDocument(
      { ...documentBase, conclusion },
      measurementAllowedIds(allowed, attributed.facets, attributed.functions),
    );

    const reasoning = [
      `Big Five ${sources.bigFive}; MBTI ${sources.mbti}.`,
      `Derived ${document.mbti.type} and the eight positions from the measured strengths; derived aspects, domains and level bands from the 30 facet scores.`,
      ...failureNotes,
    ].join(' ');

    return { document, reasoning, sources };
  }
}
