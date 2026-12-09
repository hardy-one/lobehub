import type { UserPersonalityDocument } from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import { diffDimensionStrength } from '../strengthChanges';

const document = (dimensions: { dimension: string; strength: string }[]) =>
  ({ mbti: { dimensions, type: 'XXXX' } }) as unknown as UserPersonalityDocument;

describe('diffDimensionStrength', () => {
  it('reports a dimension whose strength changed', () => {
    const changes = diffDimensionStrength(
      document([{ dimension: 'EI', strength: 'tentative' }]),
      document([{ dimension: 'EI', strength: 'stable' }]),
    );

    expect(changes).toEqual([{ dimension: 'EI', from: 'tentative', to: 'stable' }]);
  });

  it('stays silent when nothing changed and on the first round', () => {
    expect(
      diffDimensionStrength(
        document([{ dimension: 'EI', strength: 'stable' }]),
        document([{ dimension: 'EI', strength: 'stable' }]),
      ),
    ).toEqual([]);

    expect(
      diffDimensionStrength(null, document([{ dimension: 'EI', strength: 'stable' }])),
    ).toEqual([]);
  });
});
