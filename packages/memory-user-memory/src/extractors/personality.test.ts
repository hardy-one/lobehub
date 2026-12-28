import { renderPlaceholderTemplate } from '@lobechat/context-engine';
import type { ModelRuntime } from '@lobechat/model-runtime';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { personalityPrompt } from '../prompts';
import type { ExtractorTemplateProps } from '../types';
import { PersonalityExtractor } from './personality';

const runtimeMock = { generateObject: vi.fn() } as unknown as ModelRuntime;
const extractorConfig = {
  agent: 'layer-personality' as const,
  model: 'gpt-mock',
  modelRuntime: runtimeMock,
};

const templateOptions: ExtractorTemplateProps = {
  availableCategories: ['work', 'personal'],
  language: 'English',
  retrievedContexts: ['existing context'],
  retrievedIdentitiesContext: 'identity context',
  sessionDate: '2024-06-01',
  topK: 3,
  username: 'User',
};

const getProps = (extractor: PersonalityExtractor) =>
  (
    extractor as unknown as {
      getTemplateProps: (
        o: ExtractorTemplateProps,
      ) => Parameters<typeof renderPlaceholderTemplate>[1];
    }
  ).getTemplateProps;

describe('PersonalityExtractor template props', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('returns full template props from options including availableCategories', () => {
    const extractor = new PersonalityExtractor(extractorConfig);

    expect(getProps(extractor)(templateOptions)).toEqual({
      availableCategories: templateOptions.availableCategories,
      language: templateOptions.language,
      recentMessages: 'No recent messages provided.',
      retrievedContext: 'existing context',
      retrievedIdentitiesContext: 'identity context',
      sessionDate: templateOptions.sessionDate,
      topK: templateOptions.topK,
      username: templateOptions.username,
    });
  });

  it('renders the personality prompt without leftover placeholders', async () => {
    const extractor = new PersonalityExtractor(extractorConfig);

    await extractor.ensurePromptTemplate();
    const rendered = renderPlaceholderTemplate(
      personalityPrompt,
      getProps(extractor)(templateOptions),
    );

    expect(rendered).not.toContain('{{');
    expect(rendered).not.toContain('}}');
    expect(rendered).toContain('Available memory categories: work, personal');
  });
});
