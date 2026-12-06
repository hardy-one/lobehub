import { describe, expect, it } from 'vitest';

import { personalityDocumentFixture } from '../../../types/src/userMemory/__tests__/personality.fixture';
import {
  describeDomainLevel,
  personalitySynthesisDocumentSchema,
  UserPersonalityDocumentSchema,
} from './personality';

describe('describeDomainLevel', () => {
  it.each([
    [0, 'low'],
    [39, 'low'],
    [39.99, 'low'],
    [40, 'medium'],
    [59, 'medium'],
    [59.99, 'medium'],
    [60, 'high'],
    [100, 'high'],
  ] as const)('maps score %s to %s', (score, level) => {
    expect(describeDomainLevel(score)).toBe(level);
  });

  it('rejects non-finite scores', () => {
    expect(() => describeDomainLevel(Number.NaN)).toThrow(/finite/);
  });
});

describe('Big Five domain level schema', () => {
  it('accepts the stored document fixture', () => {
    expect(UserPersonalityDocumentSchema.safeParse(personalityDocumentFixture).success).toBe(true);
  });

  it('requires level on every domain', () => {
    const document = structuredClone(personalityDocumentFixture);
    const withoutLevel = {
      ...document,
      bigFive: {
        ...document.bigFive,
        domains: document.bigFive.domains.map(({ level: _level, ...domain }) => domain),
      },
    };

    expect(UserPersonalityDocumentSchema.safeParse(withoutLevel).success).toBe(false);
  });

  it('rejects a level that disagrees with the score', () => {
    const document = structuredClone(personalityDocumentFixture);
    document.bigFive.domains[0].score = 55;
    document.bigFive.domains[0].level = 'high';

    const result = UserPersonalityDocumentSchema.safeParse(document);
    expect(result.success).toBe(false);
    expect(
      result.error?.issues.some((issue) => issue.message.includes('does not match score')),
    ).toBe(true);
  });

  it('keeps level out of the Step 2 synthesis contract', () => {
    const domains = personalitySynthesisDocumentSchema.shape.bigFive.shape.domains.element.shape;
    expect(Object.keys(domains)).not.toContain('level');
  });
});
