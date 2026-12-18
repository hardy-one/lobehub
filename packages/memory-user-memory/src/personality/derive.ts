import type {
  PersonalityBigFiveFacet,
  PersonalityCoverageLevel,
  PersonalityEvidenceLedger,
  PersonalityFacetIntervalRecord,
  PersonalityFacetObservation,
  PersonalityFacetTier,
  PersonalityFrozenFacet,
  PersonalityIndicatorJudgement,
} from '@lobechat/types';
import { PERSONALITY_BIG_FIVE_FACETS, PERSONALITY_INDICATOR_SET_VERSION } from '@lobechat/types';

import { PERSONALITY_INDICATOR_IDS_BY_FACET } from './indicators';

/**
 * Derivation of every Big Five reading from the evidence ledger.
 *
 * This module is the only place a number comes from: `hit`, `miss`, the posterior interval and the
 * dispersion are computed on demand from judgements and counts, so a stored value never becomes the
 * next round's score input (the failure mode of the replaced score-plus-trend state machine).
 * `applyFacetFreezes` records only the previous-round interval baseline the stability check compares
 * against; it is never fed back as a score.
 *
 * Two boundaries are fixed here rather than in a caller:
 *
 * - `n/a` and `pending` never enter a hit-rate denominator. A facet with no opportunity has an
 *   undefined rate, not a midpoint.
 * - a direction word ("this behaviour shows up more often than not") needs `n >= 60`. Twelve
 *   decisions give a ±0.25 interval, which is precision, not a direction.
 */

/** One facet's reading-ability: interval, effective count and the checks a freeze needs. */
export interface PersonalityFacetReading {
  /** Point estimate `hit / (hit + miss)`; `null` when `n = 0` (undefined, not 0.5). */
  hitRate: null | number;
  /** Posterior 95% interval of the hit rate; the full `[0.025, 0.975]` prior band at `n = 0`. */
  interval: [number, number];
  observation: PersonalityFacetObservation;
  pendingRate: number;
}

/** Convergence thresholds, all of them from §7.1 of the design. */
export const PERSONALITY_CONVERGENCE = {
  /** A facet needs this share of its indicators answered before it may freeze. */
  coverageRatio: 2 / 3,
  /** Largest posterior interval width that still counts as precise enough to stop re-judging. */
  maxIntervalWidth: 0.5,
  /** `pending / all judgements` above this points at a badly written indicator, not a user. */
  maxPendingRate: 0.2,
  /** Largest cross-window dispersion (`τ`) a facet may show and still be called settled. */
  maxSpread: 0.15,
  /** Smallest overlap of two independent runs' intervals, as a share of the narrower one. */
  minOverlapRatio: 0.5,
  /** Smallest effective count (`hit + miss`) for a freeze. */
  minEffective: 12,
  /** Windows used for the dispersion estimate. */
  spreadWindows: 3,
} as const;

/** `hit + miss` needed before a direction may be stated (§6.4). */
export const PERSONALITY_DIRECTION_MIN_EFFECTIVE = 60;

/** `hit + miss` needed before a facet may leave "no data" (§9.2). */
export const PERSONALITY_TIER_MIN_EFFECTIVE = 3;

const logGamma = (value: number): number => {
  // Lanczos approximation; enough accuracy for a quantile used as a threshold.
  const coefficients = [
    676.520_368_121_885_1, -1259.139_216_722_402_8, 771.323_428_777_653_1, -176.615_029_162_140_6,
    12.507_343_278_686_905, -0.138_571_095_265_720_12, 9.984_369_578_019_572e-6,
    1.505_632_735_149_311_6e-7,
  ];
  if (value < 0.5) {
    return Math.log(Math.PI / Math.sin(Math.PI * value)) - logGamma(1 - value);
  }

  const shifted = value - 1;
  let series = 0.999_999_999_999_809_9;
  for (const [index, coefficient] of coefficients.entries()) {
    series += coefficient / (shifted + index + 1);
  }
  const t = shifted + coefficients.length - 0.5;

  return 0.5 * Math.log(2 * Math.PI) + (shifted + 0.5) * Math.log(t) - t + Math.log(series);
};

const betaContinuedFraction = (a: number, b: number, x: number): number => {
  const maxIterations = 200;
  const epsilon = 3e-12;
  const tiny = 1e-30;
  const qab = a + b;
  const qap = a + 1;
  const qam = a - 1;
  let c = 1;
  let d = 1 - (qab * x) / qap;
  if (Math.abs(d) < tiny) d = tiny;
  d = 1 / d;
  let h = d;

  for (let iteration = 1; iteration <= maxIterations; iteration += 1) {
    const m2 = 2 * iteration;
    let aa = (iteration * (b - iteration) * x) / ((qam + m2) * (a + m2));
    d = 1 + aa * d;
    if (Math.abs(d) < tiny) d = tiny;
    c = 1 + aa / c;
    if (Math.abs(c) < tiny) c = tiny;
    d = 1 / d;
    h *= d * c;

    aa = (-(a + iteration) * (qab + iteration) * x) / ((a + m2) * (qap + m2));
    d = 1 + aa * d;
    if (Math.abs(d) < tiny) d = tiny;
    c = 1 + aa / c;
    if (Math.abs(c) < tiny) c = tiny;
    d = 1 / d;
    const delta = d * c;
    h *= delta;

    if (Math.abs(delta - 1) < epsilon) break;
  }

  return h;
};

const regularizedIncompleteBeta = (x: number, a: number, b: number): number => {
  if (x <= 0) return 0;
  if (x >= 1) return 1;

  const front = Math.exp(
    logGamma(a + b) - logGamma(a) - logGamma(b) + a * Math.log(x) + b * Math.log(1 - x),
  );

  return x < (a + 1) / (a + b + 2)
    ? (front * betaContinuedFraction(a, b, x)) / a
    : 1 - (front * betaContinuedFraction(b, a, 1 - x)) / b;
};

const betaCdf = (x: number, a: number, b: number): number => regularizedIncompleteBeta(x, a, b);

/**
 * Quantile of `Beta(a, b)` by bisection on its CDF. The CDF is monotone, so 80 halvings put the
 * result far below the precision any threshold in this module needs.
 */
export const betaQuantile = (probability: number, a: number, b: number): number => {
  if (!(probability > 0 && probability < 1)) {
    throw new RangeError(`A beta quantile needs a probability in (0, 1), received ${probability}.`);
  }

  let low = 0;
  let high = 1;
  for (let iteration = 0; iteration < 80; iteration += 1) {
    const middle = (low + high) / 2;
    if (betaCdf(middle, a, b) < probability) low = middle;
    else high = middle;
  }

  return (low + high) / 2;
};

/**
 * Posterior 95% interval of the hit rate: `Beta(1 + hit, 1 + miss)`.
 *
 * The uniform prior does exactly one job — it keeps the interval defined at `n = 0` and wide at
 * small `n`. It carries no direction, so an unobserved facet does not quietly become "middle".
 */
export const betaInterval = (hit: number, miss: number, level = 0.95): [number, number] => {
  const tail = (1 - level) / 2;

  return [betaQuantile(tail, 1 + hit, 1 + miss), betaQuantile(1 - tail, 1 + hit, 1 + miss)];
};

const coverageOf = (answered: number, total: number): PersonalityCoverageLevel => {
  if (answered === 0) return 'none';
  const ratio = answered / total;
  if (ratio >= 2 / 3) return 'most';
  if (ratio >= 1 / 3) return 'half';

  return 'few';
};

interface CountedJudgements {
  hit: number;
  miss: number;
  nA: number;
  pending: number;
  /** `indicatorId` → `messageId`, or the caller's per-record fallback when none is cited. */
  seen: Set<string>;
}

const addJudgement = (
  counted: CountedJudgements,
  entry: PersonalityIndicatorJudgement,
  fallbackKey: string,
): void => {
  const key = `${entry.indicatorId}:${entry.messageId ?? fallbackKey}`;
  if (counted.seen.has(key)) return;
  counted.seen.add(key);

  if (entry.code === 'hit') counted.hit += 1;
  else if (entry.code === 'miss') counted.miss += 1;
  else if (entry.code === 'n/a') counted.nA += 1;
  else counted.pending += 1;
};

/**
 * Collects the codes one facet's indicators carry, across every window that is still stored plus
 * the folded counts. `hit`/`miss` are deduplicated by `(indicatorId, messageId)`: the same utterance
 * cannot be a second opportunity for the same indicator.
 */
const collectFacetCounts = (
  ledger: PersonalityEvidenceLedger,
  facet: PersonalityBigFiveFacet,
): { counted: CountedJudgements; answered: Set<string> } => {
  const ids = new Set(PERSONALITY_INDICATOR_IDS_BY_FACET[facet] ?? []);
  const counted: CountedJudgements = {
    hit: 0,
    miss: 0,
    nA: 0,
    pending: 0,
    seen: new Set(),
  };
  const answered = new Set<string>();

  for (const [windowIndex, window] of ledger.windows.entries()) {
    for (const [entryIndex, entry] of window.entries.entries()) {
      if (!ids.has(entry.indicatorId)) continue;
      const before = counted.seen.size;
      addJudgement(counted, entry, `window-${windowIndex}-entry-${entryIndex}`);
      if (counted.seen.size === before) continue;
      if (entry.code === 'hit' || entry.code === 'miss') answered.add(entry.indicatorId);
    }
  }

  for (const indicatorId of ids) {
    const rolled = ledger.rollup[indicatorId];
    if (!rolled) continue;
    counted.hit += rolled.hit;
    counted.miss += rolled.miss;
    counted.nA += rolled.nA;
    counted.pending += rolled.pending;
    if (rolled.hit + rolled.miss > 0) answered.add(indicatorId);
  }

  return { answered, counted };
};

const tierOf = (n: number, interval: [number, number], isFrozen: boolean): PersonalityFacetTier => {
  if (n < PERSONALITY_TIER_MIN_EFFECTIVE) return 'none';
  const [low, high] = interval;

  if (n >= PERSONALITY_DIRECTION_MIN_EFFECTIVE && low > 0.5)
    return isFrozen ? 'strong' : 'moderate';
  if (n >= PERSONALITY_DIRECTION_MIN_EFFECTIVE && high < 0.5) return 'few';

  return 'moderate';
};

/** One facet's observation: counts, band and coverage. Pure; no stored state is written. */
export const deriveFacetObservation = (
  ledger: null | undefined | PersonalityEvidenceLedger,
  facet: PersonalityBigFiveFacet,
): PersonalityFacetObservation => {
  const totalIndicators = (PERSONALITY_INDICATOR_IDS_BY_FACET[facet] ?? []).length;
  const empty: PersonalityFacetObservation = {
    answeredIndicators: 0,
    coverage: 'none',
    facet,
    hit: 0,
    miss: 0,
    n: 0,
    nA: 0,
    pending: 0,
    tier: 'none',
    totalIndicators,
  };
  if (!ledger) return empty;

  const { counted, answered } = collectFacetCounts(ledger, facet);
  const n = counted.hit + counted.miss;
  const interval = betaInterval(counted.hit, counted.miss);
  const frozen = ledger.frozen?.[facet];
  const isFrozen = Boolean(frozen) && !frozen?.revisedAt;

  return {
    ...empty,
    answeredIndicators: answered.size,
    coverage: coverageOf(answered.size, totalIndicators),
    hit: counted.hit,
    miss: counted.miss,
    n,
    nA: counted.nA,
    pending: counted.pending,
    tier: tierOf(n, interval, isFrozen),
  };
};

/** One facet's interval, hit rate and pending rate, computed from the ledger. */
export const deriveFacetReading = (
  ledger: null | undefined | PersonalityEvidenceLedger,
  facet: PersonalityBigFiveFacet,
): PersonalityFacetReading => {
  const observation = deriveFacetObservation(ledger, facet);
  const interval = betaInterval(observation.hit, observation.miss);
  const n = observation.n;
  const total = n + observation.nA + observation.pending;

  return {
    hitRate: n === 0 ? null : observation.hit / n,
    interval,
    observation,
    pendingRate: total === 0 ? 0 : observation.pending / total,
  };
};

/** Every facet's observation, in canonical facet order. */
export const deriveFacetObservations = (
  ledger: null | undefined | PersonalityEvidenceLedger,
): PersonalityFacetObservation[] =>
  PERSONALITY_BIG_FIVE_FACETS.map((facet) => deriveFacetObservation(ledger, facet));

/** Share of one facet's indicators that carry at least one `hit` / `miss`. */
export const deriveFacetCoverageRatio = (
  ledger: null | undefined | PersonalityEvidenceLedger,
  facet: PersonalityBigFiveFacet,
): number => {
  const observation = deriveFacetObservation(ledger, facet);

  return observation.totalIndicators === 0
    ? 0
    : observation.answeredIndicators / observation.totalIndicators;
};

/** Cross-window consistency of one facet, approximated with a one-way ANOVA (`ICC(1)`). */
export interface PersonalityFacetConsistency {
  /** Share of the total variance that sits between windows. `null` when not estimable. */
  icc1: null | number;
  /** Cross-window standard deviation (`τ`) implied by the same model. `null` when not estimable. */
  spread: null | number;
  /** Windows with at least one decision that entered the estimate. */
  windows: number;
}

/**
 * Estimates how much a facet's behaviour depends on the situation, from the last
 * `spreadWindows` windows that produced a decision.
 *
 * The design names a Beta-binomial random-effects model; the ANOVA approximation answers the same
 * question (how much of the variance is between windows rather than inside them) without a new
 * dependency, and it is only read as a threshold check. Fewer than two windows, or a facet whose
 * last three windows are all identical, cannot separate the two variance components, so `spread` is
 * `null` and the freeze condition stays unmet instead of being assumed stable.
 */
export const estimateFacetConsistency = (
  ledger: null | undefined | PersonalityEvidenceLedger,
  facet: PersonalityBigFiveFacet,
): PersonalityFacetConsistency => {
  if (!ledger) return { icc1: null, spread: null, windows: 0 };

  const ids = new Set(PERSONALITY_INDICATOR_IDS_BY_FACET[facet] ?? []);
  const groups: Array<{ hit: number; n: number }> = [];

  for (const [windowIndex, window] of ledger.windows.entries()) {
    const counted: CountedJudgements = { hit: 0, miss: 0, nA: 0, pending: 0, seen: new Set() };
    for (const [entryIndex, entry] of window.entries.entries()) {
      if (ids.has(entry.indicatorId)) {
        addJudgement(counted, entry, `window-${windowIndex}-entry-${entryIndex}`);
      }
    }
    if (counted.hit + counted.miss > 0)
      groups.push({ hit: counted.hit, n: counted.hit + counted.miss });
  }

  const recent = groups.slice(-PERSONALITY_CONVERGENCE.spreadWindows);
  if (recent.length < 2) return { icc1: null, spread: null, windows: recent.length };

  const total = recent.reduce((sum, group) => sum + group.n, 0);
  const overall = recent.reduce((sum, group) => sum + group.hit, 0) / total;
  const between = recent.reduce(
    (sum, group) => sum + group.n * (group.hit / group.n - overall) ** 2,
    0,
  );
  const within = recent.reduce(
    (sum, group) => sum + group.n * (group.hit / group.n) * (1 - group.hit / group.n),
    0,
  );
  const meanSize = total / recent.length;
  const meanSquareBetween = between / (recent.length - 1);
  const meanSquareWithin = within / Math.max(1, total - recent.length);
  const denominator = meanSquareBetween + (meanSize - 1) * meanSquareWithin;
  const icc1 =
    denominator <= 0
      ? null
      : Math.max(0, Math.min(1, (meanSquareBetween - meanSquareWithin) / denominator));
  const spread =
    icc1 === null
      ? null
      : Math.sqrt(Math.max(0, (meanSquareBetween - meanSquareWithin) / meanSize));

  return { icc1, spread, windows: recent.length };
};

/** The five convergence checks of §7.1, each reported separately so a freeze can be audited. */
export interface PersonalityConvergenceChecks {
  coverage: boolean;
  effectiveCount: boolean;
  intervalWidth: boolean;
  pendingRate: boolean;
  /** Cross-window dispersion (`τ`) is estimable and within the threshold (§6.5). */
  spread: boolean;
  /** Two independent runs' intervals overlap by at least half of the narrower one. */
  stability: boolean;
}

export interface PersonalityConvergenceResult {
  checks: PersonalityConvergenceChecks;
  /** `true` only when all five conditions hold. */
  converged: boolean;
  /** Machine-readable reason the facet cannot freeze yet; `null` when it can. */
  reason: null | string;
}

/** Share of the narrower interval that two independent measurements share. */
export const intervalOverlapRatio = (first: [number, number], second: [number, number]): number => {
  const overlap = Math.min(first[1], second[1]) - Math.max(first[0], second[0]);
  const narrower = Math.min(first[1] - first[0], second[1] - second[0]);
  if (narrower <= 0) return overlap >= 0 ? 1 : 0;

  return Math.max(0, overlap / narrower);
};

/**
 * Whether the evidence behind a facet actually changed since the previous baseline. A carried-over
 * round writes the same counts again; without this check the interval would overlap itself at 1.0
 * and a single measurement would satisfy `stability` just by being run twice.
 */
const hasEvidenceChanged = (
  previous: PersonalityFacetIntervalRecord,
  observation: PersonalityFacetObservation,
): boolean => {
  if (previous.hit === undefined || previous.miss === undefined) {
    return previous.n !== observation.n;
  }

  return (
    previous.hit !== observation.hit ||
    previous.miss !== observation.miss ||
    previous.n !== observation.n ||
    (previous.nA !== undefined && previous.nA !== observation.nA) ||
    (previous.pending !== undefined && previous.pending !== observation.pending)
  );
};

/**
 * Applies §7.1 to one facet.
 *
 * `previous` is the baseline derived from the previous persisted round (`facetIntervals` in the
 * ledger), not the frozen reading: a frozen facet skips this check entirely, and an unfrozen one
 * has no freeze record. `stability` also requires the evidence basis to differ from that baseline:
 * a carried-over round with no new evidence must not compare an interval with itself. Without a
 * previous round, condition 4 cannot be satisfied — one measurement is not enough to call a facet
 * stable.
 */
export const evaluateFacetConvergence = (
  ledger: null | undefined | PersonalityEvidenceLedger,
  facet: PersonalityBigFiveFacet,
  options: { previous?: PersonalityFacetIntervalRecord } = {},
): PersonalityConvergenceResult => {
  const reading = deriveFacetReading(ledger, facet);
  const { observation, interval, pendingRate } = reading;
  const consistency = estimateFacetConsistency(ledger, facet);
  const coverageRatio =
    observation.totalIndicators === 0
      ? 0
      : observation.answeredIndicators / observation.totalIndicators;

  const checks: PersonalityConvergenceChecks = {
    coverage: coverageRatio >= PERSONALITY_CONVERGENCE.coverageRatio,
    effectiveCount: observation.n >= PERSONALITY_CONVERGENCE.minEffective,
    intervalWidth:
      interval[1] - interval[0] <= PERSONALITY_CONVERGENCE.maxIntervalWidth + Number.EPSILON,
    pendingRate: pendingRate <= PERSONALITY_CONVERGENCE.maxPendingRate,
    spread:
      consistency.spread === null ? false : consistency.spread <= PERSONALITY_CONVERGENCE.maxSpread,
    stability:
      options.previous !== undefined &&
      hasEvidenceChanged(options.previous, observation) &&
      intervalOverlapRatio(options.previous.interval, interval) >=
        PERSONALITY_CONVERGENCE.minOverlapRatio,
  };

  const converged = Object.values(checks).every(Boolean);
  if (converged) return { checks, converged, reason: null };

  const failed = (Object.keys(checks) as Array<keyof PersonalityConvergenceChecks>).filter(
    (key) => !checks[key],
  );

  return { checks, converged, reason: `not-converged:${failed.join('+')}` };
};

/**
 * Freezes every facet that converged and is not frozen yet, and re-opens a frozen facet whose new
 * interval has left its frozen reading by more than the re-open margin (§7.3).
 *
 * The record keeps the reading a facet was frozen at — interval, effective count, coverage — so the
 * freeze is auditable and a re-open has something to compare against. Nothing here writes into the
 * document or into a score; `facetIntervals` holds only the next round's stability baseline.
 */
export const applyFacetFreezes = (
  ledger: PersonalityEvidenceLedger,
  params: {
    atVersion: number;
    collectedAt: string;
    reopenMargin?: number;
  },
): PersonalityEvidenceLedger => {
  const frozen: PersonalityEvidenceLedger['frozen'] = { ...ledger.frozen };
  const facetIntervals: NonNullable<PersonalityEvidenceLedger['facetIntervals']> = {
    ...ledger.facetIntervals,
  };
  const margin = params.reopenMargin ?? 0.15;

  for (const facet of PERSONALITY_BIG_FIVE_FACETS) {
    const reading = deriveFacetReading(ledger, facet);
    const current = frozen[facet];
    const previous = ledger.facetIntervals?.[facet];

    // Record this round's derived interval plus the evidence basis so the next round can tell a
    // real new measurement from a carried-over round with the same ledger. The baseline is read
    // above, from the ledger this round started with, never from the value written here.
    facetIntervals[facet] = {
      atVersion: params.atVersion,
      hit: reading.observation.hit,
      interval: reading.interval,
      miss: reading.observation.miss,
      n: reading.observation.n,
      nA: reading.observation.nA,
      pending: reading.observation.pending,
    };

    if (current && !current.revisedAt) {
      // Re-open when the new interval's lower bound left the frozen midpoint by more than the margin.
      const midpoint = (current.interval[0] + current.interval[1]) / 2;
      if (Math.abs(reading.interval[0] - midpoint) > margin) {
        frozen[facet] = {
          ...current,
          previousInterval: current.interval,
          previousN: current.n,
          revisedAt: params.collectedAt,
          revisionReason: `interval-lower-bound-left-${margin}`,
        };
      }
      continue;
    }

    const convergence = evaluateFacetConvergence(ledger, facet, { previous });
    if (!convergence.converged) continue;

    frozen[facet] = {
      answeredIndicators: reading.observation.answeredIndicators,
      atVersion: params.atVersion,
      collectedAt: params.collectedAt,
      indicatorSetVersion: PERSONALITY_INDICATOR_SET_VERSION,
      interval: reading.interval,
      n: reading.observation.n,
      totalIndicators: reading.observation.totalIndicators,
    } satisfies PersonalityFrozenFacet;
  }

  return { ...ledger, facetIntervals, frozen };
};
