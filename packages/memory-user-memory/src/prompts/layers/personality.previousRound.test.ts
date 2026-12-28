import type { UserPersonalityDocument } from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import { buildPersonalityMbtiPrompt } from './personality';

const previous = {
  mbti: {
    dimensions: [
      {
        clarity: 'clear',
        clearRounds: 2,
        dimension: 'EI',
        evidence: [],
        lean: 'I',
        strength: 'stable',
      },
    ],
    type: 'IXXX',
  },
} as unknown as UserPersonalityDocument;

describe('buildPersonalityMbtiPrompt previous round', () => {
  it('carries the previous strength and clear rounds into the prompt', () => {
    const prompt = buildPersonalityMbtiPrompt(previous, '');

    expect(prompt).toContain('"strength":"stable"');
    expect(prompt).toContain('"clearRounds":2');
    // The prompt asks for the explicit trend instead of a prose "maintains / strengthens" answer.
    expect(prompt).toContain('`stronger` / `weaker` / `same` / `new`');
    expect(prompt).toContain('can never be counted as a second confirmation');
  });

  it('names the first round explicitly when no previous document exists', () => {
    const prompt = buildPersonalityMbtiPrompt(null, '');

    expect(prompt).toContain('PREVIOUS ROUND MBTI DIMENSIONS: none');
    expect(prompt).toContain('`new` means the previous round held no judgement');
  });
});
