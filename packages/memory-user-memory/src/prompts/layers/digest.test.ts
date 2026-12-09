import { renderPlaceholderTemplate } from '@lobechat/context-engine';
import { describe, expect, it } from 'vitest';

import { IdentityExtractor } from '../../extractors/identity';
import { PreferenceExtractor } from '../../extractors/preference';
import { identityPrompt } from './identity';
import { preferencePrompt } from './preference';

const runtimeMock = { generateObject: async () => ({}) } as any;
const config = (agent: 'layer-identity' | 'layer-preference') => ({
  agent,
  model: 'mock',
  modelRuntime: runtimeMock,
});

const items = [
  {
    description: 'Prefers concise Chinese answers',
    state: 'active',
    time: '2024-01-02T00:00:00.000Z',
  },
  {
    description: 'Works on low-latency infrastructure',
    state: 'hypothesis',
    time: '2024-02-03T00:00:00.000Z',
  },
];

describe('existing-conclusion digest in layer prompts', () => {
  it('renders the identity prompt with the old-conclusion list and incremental rules', async () => {
    const extractor = new IdentityExtractor(config('layer-identity'));
    await extractor.ensurePromptTemplate();
    const props = (extractor as any).getTemplateProps({
      existingConclusions: items,
      language: 'English',
    });
    const rendered = renderPlaceholderTemplate(identityPrompt, props);

    expect(rendered).toContain('Existing conclusions (state + one-line description + time):');
    expect(rendered).toContain('[active] Prefers concise Chinese answers');
    expect(rendered).toContain('[hypothesis] Works on low-latency infrastructure');
    expect(rendered).toContain('do not add a parallel entry');
    expect(rendered).toContain('never overwrite it silently');
    expect(rendered).not.toMatch(/\bmemory_\w+/); // no ids leaked
  });

  it('renders the preference prompt with the old-conclusion list', async () => {
    const extractor = new PreferenceExtractor(config('layer-preference'));
    await extractor.ensurePromptTemplate();
    const props = (extractor as any).getTemplateProps({
      existingConclusions: items,
      language: 'English',
    });
    const rendered = renderPlaceholderTemplate(preferencePrompt, props);

    expect(rendered).toContain('[active] Prefers concise Chinese answers');
    expect(rendered).toContain('say explicitly which one is superseded');
  });

  it('shows the empty digest message when there are no old conclusions', async () => {
    const identity = new IdentityExtractor(config('layer-identity'));
    const preference = new PreferenceExtractor(config('layer-preference'));
    await identity.ensurePromptTemplate();
    await preference.ensurePromptTemplate();

    const identityRendered = renderPlaceholderTemplate(
      identityPrompt,
      (identity as any).getTemplateProps({ language: 'English' }),
    );
    const preferenceRendered = renderPlaceholderTemplate(
      preferencePrompt,
      (preference as any).getTemplateProps({ language: 'English' }),
    );

    expect(identityRendered).toContain('No existing conclusions for this layer');
    expect(preferenceRendered).toContain('No existing conclusions for this layer');
  });
});
