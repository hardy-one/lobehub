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
