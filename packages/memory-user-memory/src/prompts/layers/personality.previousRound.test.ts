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
    const prompt = buildPersonalityMbtiPrompt(previous);

    expect(prompt).toContain('"strength":"stable"');
    expect(prompt).toContain('"clearRounds":2');
    expect(prompt).toContain('maintains, strengthens, weakens or reverses');
  });

  it('names the first round explicitly when no previous document exists', () => {
    const prompt = buildPersonalityMbtiPrompt(null);

    expect(prompt).toContain('PREVIOUS ROUND MBTI DIMENSIONS: none');
  });
});
