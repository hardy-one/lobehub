import type {
  PersonalityDimensionClarity,
  PersonalityDimensionJudgement,
  PersonalityDimensionKey,
} from '@lobechat/types';
import { PERSONALITY_DIMENSION_KEYS } from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import { resolveTypeFromDimensions } from './personalityStack';

/** One round where all four dimensions are reported with the same clarity. */
const four = (
  letters: string,
  clarity: PersonalityDimensionClarity = 'clear',
): PersonalityDimensionJudgement[] =>
  PERSONALITY_DIMENSION_KEYS.map((dimension, index) => ({
    clarity,
    dimension,
    lean: letters[index] as string,
  }));

/** One round with per-dimension clarity, for the mixed-signal cases. */
const round = (
  entries: Array<[PersonalityDimensionKey, string, PersonalityDimensionClarity?]>,
): PersonalityDimensionJudgement[] =>
  entries.map(([dimension, lean, clarity = 'clear']) => ({ clarity, dimension, lean }));

const judgementOf = (
  dimensions: readonly PersonalityDimensionJudgement[],
  dimension: PersonalityDimensionKey,
) => dimensions.find((item) => item.dimension === dimension);

describe('resolveTypeFromDimensions', () => {
  describe('the decision table', () => {
    it('carries a stored letter when the round reports undetermined for that dimension', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'I'],
          ['SN', 'S'],
          ['TF', 'undetermined'],
          ['JP', 'J'],
        ]),
        previous: { type: 'ISTJ' },
      });

      expect(result.type).toBe('ISTJ');
      expect(judgementOf(result.dimensions, 'TF')).toEqual({
        clarity: 'weak',
        clearRounds: 0,
        dimension: 'TF',
        lastChangedVersion: null,
        lean: 'T',
        strength: 'weak',
      });
      expect(result.typeSwitch).toBeNull();
      expect(result.pending).toEqual({});
    });

    it('keeps X when the first revision reports undetermined for a dimension', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'I'],
          ['SN', 'S'],
          ['TF', 'undetermined'],
          ['JP', 'J'],
        ]),
        previous: null,
      });

      expect(result.type).toBe('ISXJ');
      expect(judgementOf(result.dimensions, 'TF')).toEqual({
        clarity: 'undetermined',
        clearRounds: 0,
        dimension: 'TF',
        lastChangedVersion: null,
        lean: 'undetermined',
        strength: 'unknown',
      });
    });

    it('keeps X when the previous revision also left that dimension X', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'I'],
          ['SN', 'S'],
          ['TF', 'undetermined'],
          ['JP', 'J'],
        ]),
        previous: { type: 'ISXJ' },
      });

      expect(result.type).toBe('ISXJ');
      expect(judgementOf(result.dimensions, 'TF')).toEqual({
        clarity: 'undetermined',
        clearRounds: 0,
        dimension: 'TF',
        lastChangedVersion: null,
        lean: 'undetermined',
        strength: 'unknown',
      });
    });

    it('keeps a stored X when this round only has a weak signal', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'I'],
          ['SN', 'S'],
          ['TF', 'F', 'weak'],
          ['JP', 'J'],
        ]),
        previous: { type: 'ISXJ' },
      });

      expect(result.type).toBe('ISXJ');
      expect(judgementOf(result.dimensions, 'TF')).toEqual({
        clarity: 'undetermined',
        clearRounds: 0,
        dimension: 'TF',
        lastChangedVersion: null,
        lean: 'undetermined',
        strength: 'unknown',
      });
      expect(result.typeSwitch).toBeNull();
    });
    it('accepts a weak F on the first revision because there is no stored X to protect', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'I'],
          ['SN', 'S'],
          ['TF', 'F', 'weak'],
          ['JP', 'J'],
        ]),
        previous: null,
      });

      // With no previous revision, weak evidence is still adopted. The separate
      // "stored X stays X on a weak F" case above covers the rule-3 protection.
      expect(result.type).toBe('ISFJ');
      expect(judgementOf(result.dimensions, 'TF')).toEqual({
        clarity: 'weak',
        clearRounds: 0,
        dimension: 'TF',
        lastChangedVersion: null,
        lean: 'F',
        strength: 'weak',
      });
      expect(result.typeSwitch).toMatchObject({ dimension: 'TF', from: 'X', to: 'F' });
    });

    it('does not count carried letters as X or trigger the material floor', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'undetermined'],
          ['SN', 'undetermined'],
          ['TF', 'T'],
          ['JP', 'undetermined'],
        ]),
        previous: { type: 'ISTJ' },
      });

      expect(result.type).toBe('ISTJ');
      expect(result.dimensions.filter((item) => item.lean === 'X')).toHaveLength(0);
      expect(result.insufficientDimensions).toBe(false);
      expect(result.typeSwitch).toBeNull();
    });

    it('row 1 — an undetermined lean turns the dimension into X on a first revision', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'undetermined'],
          ['SN', 'S'],
          ['TF', 'T'],
          ['JP', 'J'],
        ]),
        previous: null,
      });

      expect(result.type).toBe('XSTJ');
      expect(judgementOf(result.dimensions, 'EI')).toEqual({
        clarity: 'undetermined',
        clearRounds: 0,
        dimension: 'EI',
        lastChangedVersion: null,
        lean: 'undetermined',
        strength: 'unknown',
      });
    });

    it('row 1 — an undetermined clarity is no signal even when it names a pole', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'E', 'undetermined'],
          ['SN', 'S'],
          ['TF', 'T'],
          ['JP', 'J'],
        ]),
        previous: null,
      });

      expect(result.type).toBe('XSTJ');
    });

    it('row 2 — a weak signal carries the letter the previous revision stored', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'E', 'weak'],
          ['SN', 'S'],
          ['TF', 'T'],
          ['JP', 'J'],
        ]),
        previous: { type: 'ISTJ' },
      });

      expect(result.type).toBe('ISTJ');
      expect(judgementOf(result.dimensions, 'EI')).toEqual({
        clarity: 'weak',
        clearRounds: 0,
        dimension: 'EI',
        lastChangedVersion: null,
        lean: 'I',
        strength: 'weak',
      });
      expect(result.typeSwitch).toBeNull();
    });

    it('row 3 — a stored X stays X when this round only has a weak signal', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'E', 'weak'],
          ['SN', 'S'],
          ['TF', 'T'],
          ['JP', 'J'],
        ]),
        previous: { type: 'XSTJ' },
      });

      expect(result.type).toBe('XSTJ');
      expect(judgementOf(result.dimensions, 'EI')).toEqual({
        clarity: 'undetermined',
        clearRounds: 0,
        dimension: 'EI',
        lastChangedVersion: null,
        lean: 'undetermined',
        strength: 'unknown',
      });
      expect(result.typeSwitch).toBeNull();
    });

    it('row 4 — a clear signal that agrees with the stored letter confirms it', () => {
      const result = resolveTypeFromDimensions({
        dimensions: four('ISTJ'),
        previous: { type: 'ISTJ' },
      });

      expect(result.type).toBe('ISTJ');
      expect(judgementOf(result.dimensions, 'EI')).toEqual({
        clarity: 'clear',
        clearRounds: 2,
        dimension: 'EI',
        lastChangedVersion: null,
        lean: 'I',
        strength: 'stable',
      });
      expect(result.pending).toEqual({});
      expect(result.typeSwitch).toBeNull();
    });

    it('row 5 — a clear but differing letter is held in pending, not applied', () => {
      const result = resolveTypeFromDimensions({
        dimensions: four('ESTJ'),
        previous: { type: 'ISTJ' },
      });

      expect(result.type).toBe('ISTJ');
      expect(result.pending).toEqual({ EI: { lean: 'E', rounds: 1 } });
      expect(result.typeSwitch).toBeNull();
    });

    it('row 6 — a clear signal fills a dimension the previous revision left X', () => {
      const result = resolveTypeFromDimensions({
        dimensions: four('ESTJ'),
        previous: { type: 'XSTJ' },
      });

      expect(result.type).toBe('ESTJ');
      expect(result.typeSwitch).toMatchObject({
        applied: true,
        dimension: 'EI',
        from: 'X',
        to: 'E',
      });
      expect(result.typeSwitch?.reason).toContain('left EI undetermined');
    });
  });

  describe('pending candidates', () => {
    it('commits only on the second consecutive round that reports the new letter', () => {
      const first = resolveTypeFromDimensions({
        dimensions: four('ESTJ'),
        previous: { type: 'ISTJ' },
      });
      const second = resolveTypeFromDimensions({
        dimensions: four('ESTJ'),
        previous: { pending: first.pending, type: first.type },
      });

      expect(first.type).toBe('ISTJ');
      expect(second.type).toBe('ESTJ');
      expect(second.pending).toEqual({});
      expect(second.typeSwitch).toMatchObject({ dimension: 'EI', from: 'I', to: 'E' });
      expect(second.typeSwitch?.reason).toContain('2 consecutive clear rounds report E');
    });

    it('clears the candidate when the round goes back to the stored letter', () => {
      const first = resolveTypeFromDimensions({
        dimensions: four('ESTJ'),
        previous: { type: 'ISTJ' },
      });
      const back = resolveTypeFromDimensions({
        dimensions: four('ISTJ'),
        previous: { pending: first.pending, type: 'ISTJ' },
      });

      expect(back.type).toBe('ISTJ');
      expect(back.pending).toEqual({});
      expect(back.typeSwitch).toBeNull();
    });

    it('holds every dimension that is still waiting after one round', () => {
      const result = resolveTypeFromDimensions({
        dimensions: four('ENFP'),
        previous: { type: 'ISTJ' },
      });

      expect(result.type).toBe('ISTJ');
      expect(result.pending).toEqual({
        EI: { lean: 'E', rounds: 1 },
        JP: { lean: 'P', rounds: 1 },
        SN: { lean: 'N', rounds: 1 },
        TF: { lean: 'F', rounds: 1 },
      });
    });

    it('commits every dimension that holds its new letter for two rounds', () => {
      const first = resolveTypeFromDimensions({
        dimensions: four('ENFP'),
        previous: { type: 'ISTJ' },
      });
      const second = resolveTypeFromDimensions({
        dimensions: four('ENFP'),
        previous: { pending: first.pending, type: first.type },
      });

      expect(second.type).toBe('ENFP');
      expect(second.pending).toEqual({});
      expect(second.typeSwitch).toMatchObject({ dimension: 'EI', from: 'I', to: 'E' });
      expect(second.typeSwitch?.reason).toContain('Type ISTJ → ENFP.');
      expect(second.typeSwitch?.reason).toContain('JP J → P');
    });

    it('drops a candidate the round no longer supports at all', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'E', 'weak'],
          ['SN', 'S'],
          ['TF', 'T'],
          ['JP', 'J'],
        ]),
        previous: { pending: { EI: { lean: 'E', rounds: 1 } }, type: 'ISTJ' },
      });

      expect(result.pending).toEqual({});
    });
  });

  describe('material floor', () => {
    it('flags a revision with three undetermined dimensions', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'undetermined'],
          ['SN', 'undetermined'],
          ['TF', 'undetermined'],
          ['JP', 'J'],
        ]),
        previous: null,
      });

      expect(result.type).toBe('XXXJ');
      expect(result.insufficientDimensions).toBe(true);
    });

    it('flags a revision with four undetermined dimensions', () => {
      const result = resolveTypeFromDimensions({
        dimensions: four('XXXX', 'undetermined'),
        previous: null,
      });

      expect(result.type).toBe('XXXX');
      expect(result.insufficientDimensions).toBe(true);
    });

    it('accepts a revision with two undetermined dimensions', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'undetermined'],
          ['SN', 'undetermined'],
          ['TF', 'T'],
          ['JP', 'J'],
        ]),
        previous: null,
      });

      expect(result.type).toBe('XXTJ');
      expect(result.insufficientDimensions).toBe(false);
    });
  });

  describe('previous revisions', () => {
    it('takes a first revision as is, weak signals included', () => {
      const result = resolveTypeFromDimensions({
        dimensions: round([
          ['EI', 'I', 'weak'],
          ['SN', 'S', 'weak'],
          ['TF', 'T'],
          ['JP', 'J'],
        ]),
        previous: null,
      });

      expect(result.type).toBe('ISTJ');
      expect(result.pending).toEqual({});
      expect(result.typeSwitch).toMatchObject({ dimension: 'EI', from: 'X', to: 'I' });
    });

    it('reads the stored letters from the previous judgements when there is no stored type', () => {
      const result = resolveTypeFromDimensions({
        dimensions: four('ESTJ'),
        previous: { dimensions: four('ISTJ') },
      });

      expect(result.type).toBe('ISTJ');
      expect(result.pending).toEqual({ EI: { lean: 'E', rounds: 1 } });
    });
  });

  describe('strength accumulation', () => {
    it('promotes a dimension to stable after two consecutive clear rounds in the same direction', () => {
      const first = resolveTypeFromDimensions({ dimensions: four('ISTJ'), previous: null });
      const second = resolveTypeFromDimensions({
        dimensions: four('ISTJ'),
        previous: { dimensions: first.dimensions, type: first.type },
      });

      expect(judgementOf(first.dimensions, 'EI')).toMatchObject({
        clearRounds: 1,
        strength: 'tentative',
      });
      expect(judgementOf(second.dimensions, 'EI')).toEqual({
        clarity: 'clear',
        clearRounds: 2,
        dimension: 'EI',
        lastChangedVersion: null,
        lean: 'I',
        strength: 'stable',
      });
    });

    it('keeps a single clear round tentative', () => {
      const result = resolveTypeFromDimensions({ dimensions: four('ISTJ'), previous: null });

      expect(judgementOf(result.dimensions, 'EI')).toEqual({
        clarity: 'clear',
        clearRounds: 1,
        dimension: 'EI',
        lastChangedVersion: null,
        lean: 'I',
        strength: 'tentative',
      });
    });

    it('records only pending on the first round of a switch and commits tentative on the second', () => {
      const first = resolveTypeFromDimensions({
        dimensions: four('ESTJ'),
        previous: { type: 'ISTJ' },
      });
      const second = resolveTypeFromDimensions({
        dimensions: four('ESTJ'),
        previous: { dimensions: first.dimensions, pending: first.pending, type: first.type },
      });

      expect(first.type).toBe('ISTJ');
      expect(first.pending).toEqual({ EI: { lean: 'E', rounds: 1 } });
      expect(judgementOf(first.dimensions, 'EI')).toEqual({
        clarity: 'weak',
        clearRounds: 0,
        dimension: 'EI',
        lastChangedVersion: null,
        lean: 'I',
        strength: 'weak',
      });
      expect(second.type).toBe('ESTJ');
      expect(judgementOf(second.dimensions, 'EI')).toEqual({
        clarity: 'clear',
        clearRounds: 1,
        dimension: 'EI',
        lastChangedVersion: null,
        lean: 'E',
        strength: 'tentative',
      });
    });
  });
});
