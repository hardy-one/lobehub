import { describe, expect, it } from 'vitest';

import { PERSONALITY_BIG_FIVE_FACETS, type PersonalityBigFiveDomain } from '../personality';
import {
  BIG_FIVE_DOMAIN_DESCRIPTIONS,
  BIG_FIVE_FACET_LABELS,
  COGNITIVE_FUNCTION_DESCRIPTIONS,
  MBTI_TYPE_DESCRIPTIONS,
} from '../personalityDescriptions';

const COGNITIVE_FUNCTIONS = ['Fe', 'Fi', 'Ne', 'Ni', 'Se', 'Si', 'Te', 'Ti'];
const MBTI_TYPES = [
  'ENFJ',
  'ENFP',
  'ENTJ',
  'ENTP',
  'ESFJ',
  'ESFP',
  'ESTJ',
  'ESTP',
  'INFJ',
  'INFP',
  'INTJ',
  'INTP',
  'ISFJ',
  'ISFP',
  'ISTJ',
  'ISTP',
];
const BIG_FIVE_DOMAINS = ['A', 'C', 'E', 'N', 'O'];
const BIG_FIVE_LEVELS = ['high', 'low', 'medium'];

const everyDescription = (): { key: string; value: string }[] => [
  ...Object.entries(COGNITIVE_FUNCTION_DESCRIPTIONS).map(([key, value]) => ({
    key: `function:${key}`,
    value,
  })),
  ...Object.entries(MBTI_TYPE_DESCRIPTIONS).map(([key, value]) => ({ key: `type:${key}`, value })),
  ...Object.entries(BIG_FIVE_DOMAIN_DESCRIPTIONS).flatMap(([domain, levels]) =>
    Object.entries(levels).map(([level, value]) => ({ key: `domain:${domain}.${level}`, value })),
  ),
];

describe('personality descriptions', () => {
  it('covers the eight cognitive functions', () => {
    expect(Object.keys(COGNITIVE_FUNCTION_DESCRIPTIONS).sort()).toEqual(COGNITIVE_FUNCTIONS);
  });

  it('covers the sixteen MBTI types', () => {
    expect(Object.keys(MBTI_TYPE_DESCRIPTIONS).sort()).toEqual(MBTI_TYPES);
  });

  it('covers five Big Five domains by three levels', () => {
    expect(Object.keys(BIG_FIVE_DOMAIN_DESCRIPTIONS).sort()).toEqual(BIG_FIVE_DOMAINS);

    for (const domain of BIG_FIVE_DOMAINS as PersonalityBigFiveDomain[]) {
      expect(Object.keys(BIG_FIVE_DOMAIN_DESCRIPTIONS[domain]).sort()).toEqual(BIG_FIVE_LEVELS);
    }
  });

  it('has 8 / 16 / 15 non-empty descriptions', () => {
    expect(Object.keys(COGNITIVE_FUNCTION_DESCRIPTIONS)).toHaveLength(8);
    expect(Object.keys(MBTI_TYPE_DESCRIPTIONS)).toHaveLength(16);
    expect(Object.values(BIG_FIVE_DOMAIN_DESCRIPTIONS).flatMap(Object.values)).toHaveLength(15);

    for (const { key, value } of everyDescription()) {
      expect(value.trim(), key).not.toBe('');
    }

    expect(everyDescription()).toHaveLength(39);
  });

  it('states traits only: no second person and no normative advice', () => {
    for (const { key, value } of everyDescription()) {
      expect(value, key).not.toMatch(/\bshould\b/i);
      expect(value, key).not.toMatch(/\byou\b/i);
      expect(value, key).not.toMatch(/\byour\b/i);
      expect(value, key).not.toMatch(/\byours\b/i);
      expect(value, key).not.toMatch(/\byourself\b/i);
    }
  });

  it('names the thirty facets once each, in English', () => {
    expect(Object.keys(BIG_FIVE_FACET_LABELS).sort()).toEqual(
      [...PERSONALITY_BIG_FIVE_FACETS].sort(),
    );
    expect(Object.values(BIG_FIVE_FACET_LABELS)).toHaveLength(30);

    for (const [key, value] of Object.entries(BIG_FIVE_FACET_LABELS)) {
      expect(value.trim(), key).not.toBe('');
      expect(value, key).not.toMatch(/[\u4E00-\u9FFF]/);
    }
  });

  it('is written in English', () => {
    for (const { key, value } of everyDescription()) {
      expect(value, key).not.toMatch(/[\u4E00-\u9FFF]/);
    }
  });
});
