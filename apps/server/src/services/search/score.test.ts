import { describe, expect, it } from 'vitest';

import { normalizeSearchAuthority, normalizeSearchScore } from './score';

describe('normalizeSearchScore', () => {
  it.each([
    [undefined, -1],
    [null, -1],
    [Number.NaN, -1],
    [Number.POSITIVE_INFINITY, -1],
    [Number.NEGATIVE_INFINITY, -1],
  ])('returns -1 for an absent or non-finite score: %s', (score, expected) => {
    expect(normalizeSearchScore(score)).toBe(expected);
  });

  it.each([
    [0, 0],
    [0.1234, 0.37],
    [0.95, 2.85],
    [1, 3],
  ])('maps a provider score to the shared 0–3 scale: %s', (score, expected) => {
    expect(normalizeSearchScore(score)).toBe(expected);
  });

  it.each([
    [-0.2, 0],
    [1.2, 3],
  ])('bounds an out-of-range provider score: %s', (score, expected) => {
    expect(normalizeSearchScore(score)).toBe(expected);
  });
});

describe('normalizeSearchAuthority', () => {
  it.each([
    [-1, -1],
    [0, 0],
    [3, 3],
    [4, 4],
  ])('keeps an in-range authority: %s', (authority, expected) => {
    expect(normalizeSearchAuthority(authority)).toBe(expected);
  });

  it.each([
    [undefined, -1],
    [null, -1],
    [Number.NaN, -1],
    [Number.POSITIVE_INFINITY, -1],
    [-2, -1],
    [5, -1],
  ])('returns -1 for an absent or out-of-range authority: %s', (authority, expected) => {
    expect(normalizeSearchAuthority(authority)).toBe(expected);
  });
});
