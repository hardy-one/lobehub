import { renderPlaceholderTemplate } from '@lobechat/context-engine';
import type { UserPersonalityDocument } from '@lobechat/types';
import { RequestTrigger } from '@lobechat/types';
import { z } from 'zod';

import { personalityPrompt } from '../prompts';
import {
  buildPersonalityStepOnePrompt,
  buildPersonalityStepTwoPrompt,
} from '../prompts/layers/personality';
import { PersonalityDocumentSchema, UserPersonalityDocumentSchema } from '../schemas/personality';
import type { PersonalityExtractorOptions, PersonalityExtractorTemplateProps } from '../types';
import { buildGenerateObjectSchema } from '../utils/zod';
import { BaseMemoryExtractor, parseModelOutput } from './base';
import type { PersonalityExtractionOutput } from './personalityValidation';
import { validatePersonalityOutput } from './personalityValidation';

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
  document: PersonalityDocumentSchema,
  positions: z.array(z.object({ function: z.string(), position: z.number().int().min(1).max(8) })),
  reasoning: z.string(),
  type: z.string().regex(/^[EI][SN][TF][JP]$/),
});

const extractionResultSchema = z.object({
  document: PersonalityDocumentSchema.optional(),
  step1: stepOneSchema,
  step2: stepTwoSchema,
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
    const combined = extractionResultSchema.parse({
      document: stepTwo.document,
      step1: stepOne,
      step2: stepTwo,
    });

    return validatePersonalityOutput(combined as PersonalityExtractionOutput, allowedIds);
  }
}

export { buildPersonalityStepOnePrompt, buildPersonalityStepTwoPrompt };
