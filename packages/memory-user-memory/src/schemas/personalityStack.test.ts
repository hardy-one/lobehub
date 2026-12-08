import { describe, expect, it } from 'vitest';

import {
  deriveStackFromType,
  dimensionsFromLegacyType,
  PERSONALITY_MBTI_TYPES,
  validateFunctionStack,
} from './personalityStack';

const types = PERSONALITY_MBTI_TYPES;

describe('validateFunctionStack', () => {
  it.each(types)('accepts the canonical %s stack', (type) => {
    expect(validateFunctionStack(deriveStackFromType(type)).type).toBe(type);
  });

  it('rejects positions 1 and 2 with the same attitude', () => {
    const stack = [
      { function: 'Te' as const, position: 1 },
      { function: 'Ne' as const, position: 2 },
      { function: 'Si' as const, position: 3 },
      { function: 'Fi' as const, position: 4 },
      { function: 'Ti' as const, position: 5 },
      { function: 'Se' as const, position: 6 },
      { function: 'Ni' as const, position: 7 },
      { function: 'Fe' as const, position: 8 },
    ];

    expect(() => validateFunctionStack(stack)).toThrow(/opposite attitudes/);
  });

  it('rejects positions 1 and 2 with the same judging/perceiving role', () => {
    const stack = deriveStackFromType('ESTJ').map((item) => {
      if (item.position === 2) return { ...item, function: 'Ti' as const };
      if (item.position === 5) return { ...item, function: 'Si' as const };
      return item;
    });

    expect(() => validateFunctionStack(stack)).toThrow(/alternate judging and perceiving/);
  });

  it('rejects positions 3-8 that do not match the type implied by positions 1-2', () => {
    const stack = deriveStackFromType('ESTJ').map((item) => {
      if (item.position === 3) return { ...item, function: 'Fi' as const };
      if (item.position === 4) return { ...item, function: 'Ne' as const };
      return item;
    });

    expect(() => validateFunctionStack(stack)).toThrow(/does not match/);
  });

  it('rejects duplicate positions and duplicate functions', () => {
    const duplicatePosition = deriveStackFromType('INTJ').map((item) =>
      item.position === 8 ? { ...item, position: 7 } : item,
    );
    expect(() => validateFunctionStack(duplicatePosition)).toThrow(
      /Position 7 is used more than once/,
    );

    const duplicateFunction = deriveStackFromType('INTJ').map((item) =>
      item.position === 8 ? { ...item, function: 'Ni' as const } : item,
    );
    expect(() => validateFunctionStack(duplicateFunction)).toThrow(/Ni is used more than once/);
  });
});

describe('validateFunctionStack rejects incomplete stacks', () => {
  it('requires exactly eight positions', () => {
    expect(() => validateFunctionStack(deriveStackFromType('INTJ').slice(0, 7))).toThrow(
      /exactly 8 positions/,
    );
  });
});

describe('dimensionsFromLegacyType', () => {
  it('maps each letter to its dimension as a weak judgement', () => {
    expect(dimensionsFromLegacyType('ISTJ')).toEqual([
      { clarity: 'weak', dimension: 'EI', lean: 'I' },
      { clarity: 'weak', dimension: 'SN', lean: 'S' },
      { clarity: 'weak', dimension: 'TF', lean: 'T' },
      { clarity: 'weak', dimension: 'JP', lean: 'J' },
    ]);
  });

  it('leaves X positions undetermined', () => {
    expect(dimensionsFromLegacyType('IXTJ')).toEqual([
      { clarity: 'weak', dimension: 'EI', lean: 'I' },
      { clarity: 'undetermined', dimension: 'SN', lean: 'undetermined' },
      { clarity: 'weak', dimension: 'TF', lean: 'T' },
      { clarity: 'weak', dimension: 'JP', lean: 'J' },
    ]);
    expect(dimensionsFromLegacyType('XXXX')).toEqual([
      { clarity: 'undetermined', dimension: 'EI', lean: 'undetermined' },
      { clarity: 'undetermined', dimension: 'SN', lean: 'undetermined' },
      { clarity: 'undetermined', dimension: 'TF', lean: 'undetermined' },
      { clarity: 'undetermined', dimension: 'JP', lean: 'undetermined' },
    ]);
  });

  it.each(['', 'IST', 'ISTJX', 'IZTJ', 'ISDJ', 'ISTZ'])(
    'returns no judgements for an invalid type %j',
    (type) => {
      expect(dimensionsFromLegacyType(type)).toEqual([]);
    },
  );
});
