import { describe, expect, it } from 'vitest';

import { PERSONALITY_BIG_FIVE_FACETS, type PersonalityBigFiveDomain } from '../personality';
import {
  BIG_FIVE_DOMAIN_DESCRIPTIONS,
  BIG_FIVE_FACET_LABELS,
  COGNITIVE_FUNCTION_DESCRIPTIONS,
  type LocalizedText,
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

const CJK = /[\u4E00-\u9FFF]/;

const everyDescription = (): { key: string; text: LocalizedText }[] => [
  ...Object.entries(COGNITIVE_FUNCTION_DESCRIPTIONS).map(([key, text]) => ({
    key: `function:${key}`,
    text,
  })),
  ...Object.entries(MBTI_TYPE_DESCRIPTIONS).map(([key, text]) => ({ key: `type:${key}`, text })),
  ...Object.entries(BIG_FIVE_DOMAIN_DESCRIPTIONS).flatMap(([domain, levels]) =>
    Object.entries(levels).map(([level, text]) => ({ key: `domain:${domain}.${level}`, text })),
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

  it('has 8 / 16 / 15 descriptions, each written in both languages', () => {
    expect(Object.keys(COGNITIVE_FUNCTION_DESCRIPTIONS)).toHaveLength(8);
    expect(Object.keys(MBTI_TYPE_DESCRIPTIONS)).toHaveLength(16);
    expect(Object.values(BIG_FIVE_DOMAIN_DESCRIPTIONS).flatMap(Object.values)).toHaveLength(15);

    for (const { key, text } of everyDescription()) {
      expect(text.en.trim(), key).not.toBe('');
      expect(text['zh-CN'].trim(), key).not.toBe('');
    }

    expect(everyDescription()).toHaveLength(39);
  });

  it('keeps the English side English and the Chinese side translated', () => {
    for (const { key, text } of everyDescription()) {
      expect(text.en, key).not.toMatch(CJK);
      expect(text['zh-CN'], key).toMatch(CJK);
    }
  });

  it('translates sentence for sentence: the two sides have the same sentence count', () => {
    for (const { key, text } of everyDescription()) {
      const englishSentences = text.en.split('.').length - 1;
      const chineseSentences = text['zh-CN'].split('。').length - 1;

      expect(chineseSentences, key).toBe(englishSentences);
    }
  });

  it('states traits only: no second person and no normative advice', () => {
    for (const { key, text } of everyDescription()) {
      expect(text.en, key).not.toMatch(/\bshould\b/i);
      expect(text.en, key).not.toMatch(/\byou\b/i);
      expect(text.en, key).not.toMatch(/\byour\b/i);
      expect(text.en, key).not.toMatch(/\byours\b/i);
      expect(text.en, key).not.toMatch(/\byourself\b/i);

      expect(text['zh-CN'], key).not.toMatch(/[你您]/);
      // `应当` is not listed: it occurs inside 回应 / 当下, so the marker would false-positive.
      expect(text['zh-CN'], key).not.toMatch(/应该|建议/);
    }
  });

  it('names the thirty facets once each, in English', () => {
    expect(Object.keys(BIG_FIVE_FACET_LABELS).sort()).toEqual(
      [...PERSONALITY_BIG_FIVE_FACETS].sort(),
    );
    expect(Object.values(BIG_FIVE_FACET_LABELS)).toHaveLength(30);

    for (const [key, value] of Object.entries(BIG_FIVE_FACET_LABELS)) {
      expect(value.trim(), key).not.toBe('');
      expect(value, key).not.toMatch(CJK);
    }
  });
});
