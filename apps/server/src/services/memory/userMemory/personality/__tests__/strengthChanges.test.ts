import type { UserPersonalityDocument } from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import { diffDimensionStrength, stampChangedVersions } from '../strengthChanges';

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

  it('stamps the changing round on the dimensions that changed only', () => {
    const next = document([
      { dimension: 'EI', strength: 'stable' },
      { dimension: 'SN', strength: 'weak' },
    ]);

    const stamped = stampChangedVersions(next, 7, [
      { dimension: 'EI', from: 'tentative', to: 'stable' },
    ]);
    const dimensions = stamped.mbti.dimensions as { lastChangedVersion?: number | null }[];

    expect(dimensions[0]?.lastChangedVersion).toBe(7);
    expect(dimensions[1]?.lastChangedVersion ?? null).toBe(null);
  });
});
