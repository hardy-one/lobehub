import { describe, expect, it } from 'vitest';

import { dimensionsFromLegacyType } from './personalityStack';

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
