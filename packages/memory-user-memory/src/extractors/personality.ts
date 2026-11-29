import { renderPlaceholderTemplate } from '@lobechat/context-engine';
import type { UserPersonalityDocument } from '@lobechat/types';
import { RequestTrigger } from '@lobechat/types';
import { z } from 'zod';

import { personalityPrompt } from '../prompts';
import {
  buildPersonalityStepOnePrompt,
  buildPersonalityStepTwoPrompt,
} from '../prompts/layers/personality';
import { UserPersonalityDocumentSchema } from '../schemas/personality';
import type { PersonalityExtractorOptions, PersonalityExtractorTemplateProps } from '../types';
import { BaseMemoryExtractor } from './base';
import type { PersonalityExtractionOutput } from './personalityValidation';
import { validatePersonalityOutput } from './personalityValidation';

const stepOneSchema = z.object({
  cognitiveFunctions: z.array(
    z.object({
      confidence: z.number().min(0).max(1),
      evidence: z.array(z.record(z.string(), z.unknown())),
      function: z.string(),
      strength: z.number().min(0).max(5),
    }),
  ),
  facets: z.array(
    z.object({
      confidence: z.number().min(0).max(1),
      evidence: z.array(z.record(z.string(), z.unknown())),
      facet: z.string(),
      score: z.number().min(0).max(100),
    }),
  ),
});

const stepTwoSchema = z.object({
  conclusion: z.string().min(1),
  document: z.unknown(),
  positions: z.array(z.object({ function: z.string(), position: z.number().int().min(1).max(8) })),
  reasoning: z.string(),
  type: z.string().regex(/^[EI][SN][TF][JP]$/),
});

const extractionResultSchema = z.object({
  document: z.unknown().optional(),
  step1: stepOneSchema,
  step2: stepTwoSchema,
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
    _options: PersonalityExtractorOptions,
  ): Promise<unknown> {
    return this.runtime.generateObject(
      {
        messages,
        model: this.model,
        schema: undefined,
        tools: undefined,
      },
      { metadata: { trigger: RequestTrigger.Memory } },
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
        content: 'STEP 1: score each facet and cognitive function with verbatim evidence.',
        role: 'user' as const,
      },
    ];
    const stepOneRaw = await this.callModel(stepOneMessages, resolved);
    const stepOne = stepOneSchema.parse(stepOneRaw);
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
    const stepTwoRaw = await this.callModel(stepTwoMessages, resolved);
    const stepTwo = stepTwoSchema.parse(stepTwoRaw);
    const combined = extractionResultSchema.parse({
      document: stepTwo.document,
      step1: stepOne,
      step2: stepTwo,
    });

    return validatePersonalityOutput(combined as PersonalityExtractionOutput, allowedIds);
  }
}

export { buildPersonalityStepOnePrompt, buildPersonalityStepTwoPrompt };
