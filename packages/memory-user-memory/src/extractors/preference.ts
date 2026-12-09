import {
  type ExistingConclusionDigestItem,
  preferencePrompt,
  renderExistingConclusionsDigest,
} from '../prompts';
import type { PreferenceMemory } from '../schemas';
import { PreferenceMemorySchema } from '../schemas';
import type { ExtractorOptions, ExtractorTemplateProps } from '../types';
import { buildGenerateObjectSchema } from '../utils/zod';
import { BaseMemoryExtractor } from './base';

export interface PreferenceExtractorTemplateProps extends ExtractorTemplateProps {
  existingConclusions?: ExistingConclusionDigestItem[];
}

export interface PreferenceExtractorOptions extends ExtractorOptions {
  existingConclusions?: ExistingConclusionDigestItem[];
}

export class PreferenceExtractor extends BaseMemoryExtractor<
  PreferenceMemory,
  PreferenceExtractorTemplateProps,
  PreferenceExtractorOptions
> {
  getPrompt(): string {
    return preferencePrompt;
  }

  protected getPromptName(): string {
    return 'layer-preference';
  }

  getSchema() {
    return buildGenerateObjectSchema(PreferenceMemorySchema, { name: 'preference_extraction' });
  }

  getResultSchema() {
    return PreferenceMemorySchema;
  }

  getTemplateProps(options: PreferenceExtractorOptions) {
    return {
      availableCategories: options.availableCategories,
      existingConclusionsDigest: renderExistingConclusionsDigest(options.existingConclusions),
      language: options.language,
      retrievedContext: options.retrievedContexts?.join('\n\n') || 'No similar memories retrieved.',
      sessionDate: options.sessionDate,
      topK: options.topK,
      username: options.username,
    };
  }

  buildUserPrompt(): string {
    return this.buildTaskPrompt(
      'preference',
      'Return `{ "memories": [] }` when nothing should be extracted.',
    );
  }
}
