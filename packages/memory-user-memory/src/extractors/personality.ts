import { renderPlaceholderTemplate } from '@lobechat/context-engine';
import type {
  PersonalityCognitiveFunction,
  UserPersonalityDocument,
  UserPersonalityEvidence,
} from '@lobechat/types';
import { PERSONALITY_COGNITIVE_FUNCTIONS, RequestTrigger } from '@lobechat/types';
import { z } from 'zod';

import { personalityPrompt } from '../prompts';
import {
  buildPersonalityStepOnePrompt,
  buildPersonalityStepTwoPrompt,
} from '../prompts/layers/personality';
import {
  describeDomainLevel,
  personalitySynthesisDocumentSchema,
  UserPersonalityDocumentSchema,
} from '../schemas/personality';
import type {
  DerivedPersonalityStack,
  PersonalityFunctionStrengths,
} from '../schemas/personalityStack';
import { deriveTypeFromStack, describeFunctionStackDerivation } from '../schemas/personalityStack';
import type { PersonalityExtractorOptions, PersonalityExtractorTemplateProps } from '../types';
import { buildGenerateObjectSchema } from '../utils/zod';
import { BaseMemoryExtractor, parseModelOutput } from './base';
import type { PersonalityExtractionOutput } from './personalityValidation';
import { countPersonalityEvidence, validatePersonalityOutput } from './personalityValidation';

const stepOneEvidenceSchema = z.object({
  capturedAt: z.string().datetime().optional(),
  messageId: z.string().optional(),
  quote: z.string(),
  rationale: z.string(),
  sourceId: z.string().optional(),
  traitRef: z.string().optional(),
});

const stepOneSchema = z.object({
  aspects: z
    .array(
      z.object({
        aspect: z.string(),
        confidence: z.number().min(0).max(1),
        score: z.number().min(0).max(100),
      }),
    )
    .min(10),
  cognitiveFunctions: z.array(
    z.object({
      confidence: z.number().min(0).max(1),
      evidence: z.array(stepOneEvidenceSchema),
      function: z.string(),
      strength: z.number().min(0).max(5),
    }),
  ),
  facets: z.array(
    z.object({
      confidence: z.number().min(0).max(1),
      evidence: z.array(stepOneEvidenceSchema),
      facet: z.string(),
      score: z.number().min(0).max(100),
    }),
  ),
  stepIIFacets: z
    .array(
      z.object({
        confidence: z.number().min(0).max(1),
        evidence: z.array(stepOneEvidenceSchema),
        pole: z.string(),
        strength: z.number().min(0).max(5),
      }),
    )
    .min(20),
});

const stepTwoSchema = z.object({
  conclusion: z.string().min(1),
  /**
   * Aggregation only. Evidence is inherited from Step 1; type and positions are derived from
   * the Step 1 strengths by the extractor, never generated here.
   */
  document: personalitySynthesisDocumentSchema,
  reasoning: z.string(),
});

const stepOneGenerateObjectSchema = buildGenerateObjectSchema(stepOneSchema, {
  name: 'personality_step1',
  strict: true,
});
const stepTwoGenerateObjectSchema = buildGenerateObjectSchema(stepTwoSchema, {
  name: 'personality_step2',
  strict: true,
});

const stringify = (value: unknown): string => {
  try {
    return JSON.stringify(value) ?? '';
  } catch {
    return String(value);
  }
};

type StepOneResult = z.infer<typeof stepOneSchema>;
type StepOneEvidence = z.infer<typeof stepOneEvidenceSchema>;

export interface PersonalitySynthesisTrace {
  derivation: DerivedPersonalityStack;
  reasoning: string;
}

const isCognitiveFunction = (value: string): value is PersonalityCognitiveFunction =>
  PERSONALITY_COGNITIVE_FUNCTIONS.includes(value as PersonalityCognitiveFunction);

/** The single strength source for type and position derivation: Step 1's measured values. */
const strengthsFromStepOne = (stepOne: StepOneResult): PersonalityFunctionStrengths => {
  const strengths: PersonalityFunctionStrengths = {};
  for (const assessment of stepOne.cognitiveFunctions) {
    if (!isCognitiveFunction(assessment.function)) {
      throw new Error(`Step 1 returned an unknown cognitive function: ${assessment.function}`);
    }
    if (strengths[assessment.function] !== undefined) {
      throw new Error(`Step 1 returned cognitive function ${assessment.function} more than once.`);
    }
    strengths[assessment.function] = assessment.strength;
  }
  return strengths;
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

/** Converts one Step 1 citation into the stored evidence shape, bound to the trait it supports. */
const toDocumentEvidence = (
  items: StepOneEvidence[],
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

/**
 * Top-level evidence is the union of the inherited trait citations. The same quotation kept for
 * a different trait stays separate (each entry is traceable by its own `traitRef`); duplicates
 * for the same trait and the same source are collapsed.
 */
const mergeTraitEvidence = (lists: UserPersonalityEvidence[][]): UserPersonalityEvidence[] => {
  const seen = new Set<string>();
  const merged: UserPersonalityEvidence[] = [];

  for (const evidence of lists.flat()) {
    const key = [
      evidence.traitRef,
      evidence.quote,
      evidence.sourceIds.join(','),
      evidence.messageIds.join(','),
    ].join('\u0000');
    if (seen.has(key)) continue;
    seen.add(key);
    merged.push(evidence);
  }

  return merged;
};

/**
 * Builds the stored document from Step 1 evidence and the Step 2 synthesis: every facet,
 * cognitive function and Step II pole inherits the evidence Step 1 produced for that exact
 * trait, and the top-level list aggregates those citations.
 */
const buildDocumentFromSteps = (
  stepOne: StepOneResult,
  stepTwoDocument: z.infer<typeof personalitySynthesisDocumentSchema>,
  derivation: DerivedPersonalityStack,
  conclusion: string,
  sessionDate?: string,
): UserPersonalityDocument => {
  const facetEvidence = new Map(stepOne.facets.map((item) => [item.facet, item.evidence]));
  const functionEvidence = new Map(
    stepOne.cognitiveFunctions.map((item) => [item.function, item.evidence]),
  );
  const functionStrengths = new Map(
    stepOne.cognitiveFunctions.map((item) => [item.function, item.strength]),
  );
  const functionConfidence = new Map(
    stepOne.cognitiveFunctions.map((item) => [item.function, item.confidence]),
  );
  const poleEvidence = new Map(stepOne.stepIIFacets.map((item) => [item.pole, item.evidence]));

  const facets = stepTwoDocument.bigFive.facets.map((facet) => ({
    ...facet,
    evidence: toDocumentEvidence(
      facetEvidence.get(facet.facet) ?? [],
      `bigFive.facets.${facet.facet}`,
      sessionDate,
    ),
  }));
  const cognitiveFunctions = derivation.positions.map(({ function: functionName, position }) => ({
    confidence: functionConfidence.get(functionName) ?? 0,
    evidence: toDocumentEvidence(
      functionEvidence.get(functionName) ?? [],
      `mbti.cognitiveFunctions.${functionName}`,
      sessionDate,
    ),
    function: functionName,
    position,
    strength: functionStrengths.get(functionName) ?? 0,
  }));
  const stepIIFacets = stepTwoDocument.mbti.stepIIFacets.map((facet) => ({
    ...facet,
    evidence: toDocumentEvidence(
      poleEvidence.get(facet.pole) ?? [],
      `mbti.stepIIFacets.${facet.pole}`,
      sessionDate,
    ),
  }));

  return {
    ...stepTwoDocument,
    conclusion,
    bigFive: {
      ...stepTwoDocument.bigFive,
      domains: stepTwoDocument.bigFive.domains.map((domain) => ({
        ...domain,
        level: describeDomainLevel(domain.score),
      })),
      facets,
    },
    evidence: mergeTraitEvidence([
      ...facets.map((facet) => facet.evidence),
      ...cognitiveFunctions.map((assessment) => assessment.evidence),
      ...stepIIFacets.map((facet) => facet.evidence),
    ]),
    mbti: {
      cognitiveFunctions,
      stepIIFacets,
      type: derivation.type,
    },
  };
};

/**
 * Two-step personality extraction: step 1 scores individual facets/functions against real
 * quotations; step 2 synthesizes the MBTI type, function stack and final document. Only the
 * final document is returned, validated against the stored contract and this round's IDs.
 */
export class PersonalityExtractor extends BaseMemoryExtractor<
  UserPersonalityDocument,
  PersonalityExtractorTemplateProps,
  PersonalityExtractorOptions
> {
  /** Diagnostics from the most recent run; the persisted document is still the return value. */
  lastSynthesis?: PersonalitySynthesisTrace;

  protected getPrompt(): string {
    return personalityPrompt;
  }

  protected getPromptName(): string {
    return 'layer-personality';
  }

  protected getResultSchema() {
    return UserPersonalityDocumentSchema;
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
      'Return empty evidence arrays when no real material supports a facet or function.',
    );
  }

  private async callModel(
    messages: Array<{ content: string; role: 'system' | 'user' }>,
    options: PersonalityExtractorOptions,
    schema: ReturnType<typeof buildGenerateObjectSchema>,
  ): Promise<unknown> {
    return this.runtime.generateObject(
      {
        messages,
        model: this.model,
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

  /** Runs both extraction steps and returns a validated UserPersonalityDocument. */
  async structuredCall(options?: PersonalityExtractorOptions): Promise<UserPersonalityDocument> {
    await this.ensurePromptTemplate();
    const resolved = options ?? {};
    const systemPrompt = renderPlaceholderTemplate(
      this.promptTemplate || '',
      this.getTemplateProps(resolved),
    );
    const allowedIds = {
      messageIds: resolved.messageIds ?? [],
      sourceIds: resolved.sourceIds ?? [],
    };

    const stepOneMessages = [
      { content: systemPrompt, role: 'system' as const },
      ...((resolved.additionalMessages || []) as Array<{
        content: string;
        role: 'system' | 'user';
      }>),
      {
        content:
          'STEP 1: score all 30 Big Five facets, 10 aspects, 20 Step II facets and 8 cognitive functions (facet and cognitive-function item scoring) with verbatim User-utterance evidence.',
        role: 'user' as const,
      },
    ];
    const stepOneRaw = await this.callModel(stepOneMessages, resolved, stepOneGenerateObjectSchema);
    const stepOne = parseModelOutput(stepOneSchema, stepOneRaw, this.agent, this.model);
    const stepOneSummary = stringify(stepOne);

    const stepTwoMessages = [
      { content: systemPrompt, role: 'system' as const },
      ...((resolved.additionalMessages || []) as Array<{
        content: string;
        role: 'system' | 'user';
      }>),
      {
        content: buildPersonalityStepTwoPrompt(
          stepOneSummary,
          allowedIds.sourceIds,
          allowedIds.messageIds,
        ),
        role: 'user' as const,
      },
    ];
    const stepTwoRaw = await this.callModel(stepTwoMessages, resolved, stepTwoGenerateObjectSchema);
    const stepTwo = parseModelOutput(stepTwoSchema, stepTwoRaw, this.agent, this.model);
    const strengths = strengthsFromStepOne(stepOne);
    const derivation = deriveTypeFromStack(strengths);
    derivation.reasoning = describeFunctionStackDerivation(derivation, strengths);
    const reasoning = [derivation.reasoning, stepTwo.reasoning].filter(Boolean).join('\n\n');
    this.lastSynthesis = { derivation, reasoning };

    const document = buildDocumentFromSteps(
      stepOne,
      stepTwo.document,
      derivation,
      stepTwo.conclusion,
      resolved.sessionDate,
    );
    const validated = validatePersonalityOutput(
      {
        document,
        step1: stepOne,
        step2: {
          ...stepTwo,
          positions: derivation.positions,
          reasoning,
          type: derivation.type,
        },
      } as PersonalityExtractionOutput,
      allowedIds,
    );

    // An evidence-free profile is not a personality observation: refuse to hand it to the
    // service layer, whose write transaction then never runs.
    if (countPersonalityEvidence(validated) === 0) {
      throw new Error(
        'Personality extraction produced no evidence; refusing to persist an unsupported profile.',
      );
    }

    return validated;
  }
}

export { buildPersonalityStepOnePrompt, buildPersonalityStepTwoPrompt };
