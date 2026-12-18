import type { UserPersonalityDocument } from '@lobechat/types';

export interface DimensionStrengthChange {
  dimension: string;
  from: string;
  to: string;
}

/**
 * Dimension strengths that changed between two revisions, for the per-round `strengthChanges`
 * log line. A first round has nothing to compare against and reports nothing.
 */
export const diffDimensionStrength = (
  previous: UserPersonalityDocument | null,
  next: UserPersonalityDocument,
): DimensionStrengthChange[] => {
  if (!previous) return [];

  const before = new Map(
    (previous.mbti.dimensions ?? []).map((item) => [item.dimension, item.strength ?? 'unknown']),
  );

  return (next.mbti.dimensions ?? []).flatMap((item) => {
    const from = before.get(item.dimension);
    const to = item.strength ?? 'unknown';
    return from === undefined || from === to ? [] : [{ dimension: item.dimension, from, to }];
  });
};

/**
 * Stamps every dimension whose strength changed with the revision that changed it. Unchanged
 * dimensions keep the version they were last touched in, so the UI can say how stale a judgement is.
 */
export const stampChangedVersions = (
  document: UserPersonalityDocument,
  previous: UserPersonalityDocument | null,
  version: number,
  changes: DimensionStrengthChange[],
): UserPersonalityDocument => {
  const changed = new Set(changes.map((change) => change.dimension));
  const carried = new Map(
    (previous?.mbti.dimensions ?? []).map((item) => [
      item.dimension,
      item.lastChangedVersion ?? null,
    ]),
  );

  return {
    ...document,
    mbti: {
      ...document.mbti,
      dimensions: (document.mbti.dimensions ?? []).map((dimension) => ({
        ...dimension,
        lastChangedVersion: changed.has(dimension.dimension)
          ? version
          : (carried.get(dimension.dimension) ?? dimension.lastChangedVersion ?? null),
      })),
    },
  };
};
