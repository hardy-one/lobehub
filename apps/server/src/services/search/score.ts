/**
 * Normalize provider relevance scores to the 0–3 scale exposed by search.
 *
 * Exa, Tavily and Anspire document their scores as values in the 0–1 range.
 * Missing or malformed scores map to -1 (unknown) instead of a misleading 0,
 * so one result cannot make the model-facing thresholds meaningless.
 */
export const normalizeSearchScore = (score: number | null | undefined): number => {
  if (typeof score !== 'number' || !Number.isFinite(score)) return -1;

  const boundedScore = Math.min(Math.max(score, 0), 1);

  return Number((boundedScore * 3).toFixed(2));
};

/**
 * Normalize provider source-site authority to the 0–4 scale exposed by search.
 *
 * -1 means unknown. Values outside the documented range are treated as unknown
 * as well, so the model never sees an out-of-range authority.
 */
export const normalizeSearchAuthority = (authority: number | null | undefined): number => {
  if (
    typeof authority === 'number' &&
    Number.isFinite(authority) &&
    authority >= -1 &&
    authority <= 4
  ) {
    return authority;
  }

  return -1;
};
