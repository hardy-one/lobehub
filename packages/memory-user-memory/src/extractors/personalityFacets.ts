import type {
  PersonalityBigFiveFacet,
  PersonalityFacetConfirmationState,
  PersonalityFacetTrend,
  UserPersonalityDocument,
  UserPersonalityEvidence,
} from '@lobechat/types';

import {
  mergeFacetCountedFingerprints,
  personalityEvidenceFingerprints,
} from '../schemas/personalityConfirmation';

/** Facet ids, used to name the items rule 1 touched in `metadata`. */
export interface PersonalityItemNames {
  facets: PersonalityBigFiveFacet[];
}

/**
 * Facet-level carry-overs, keyed by the reason they happened. Both reasons share the same
 * metadata field so a reader never has to reconcile two independent lists of inherited facets.
 */
export interface PersonalityFacetCarryOvers {
  'no-evidence': PersonalityBigFiveFacet[];
  'unattributed-evidence': PersonalityBigFiveFacet[];
}

/**
 * Facets whose score comes from neither this round nor the previous revision: both lacked
 * usable evidence, so the score sits at the unsupported midpoint.
 */
export interface PersonalityUnmeasuredFacets {
  facets: PersonalityBigFiveFacet[];
}

/**
 * One merged Big Five facet: the score the round measured, the quotations behind it, and the trend
 * it stated against the previous revision. A carried-over facet has no trend — nothing was stated
 * this round, which the facet resolution reads as `same`.
 */
export interface MeasuredFacet {
  confidence: number;
  evidence: UserPersonalityEvidence[];
  facet: PersonalityBigFiveFacet;
  score: number;
  trend?: PersonalityFacetTrend;
}

/**
 * Score given to a facet whose measurement carries no evidence and for which the previous revision
 * has no facet to inherit from. 50 is the scale midpoint: it claims neither a high nor a low
 * tendency, which is all an unsupported facet can honestly say.
 */
const UNSUPPORTED_FACET_SCORE = 50;

/**
 * Whether an item still carries usable evidence. The stored evidence shape requires a non-empty
 * quote, but an item can reach this layer with entries whose text was emptied, and counting array
 * length alone would let such an item pass as supported. Emptiness here means "no quotation left",
 * not "no array entries".
 */
export const hasEvidenceContent = (evidence: readonly UserPersonalityEvidence[]): boolean =>
  evidence.some((item) => item.quote.trim().length > 0);

/**
 * Rule 1 for Big Five: a facet the model scored without evidence was not measured this round, so
 * its previous score (with the evidence that supported it, and the confidence attached to it) is
 * carried over instead of the score the model guessed. A facet with no previous revision to
 * inherit from is floored at `UNSUPPORTED_FACET_SCORE`.
 *
 * Runs on a freshly measured half, before attribution. Attribution can also strip every quotation
 * from a facet that measured some; that case is carried over after attribution by
 * `carryOverUnattributedFacets`.
 */
export const carryOverUnsupportedFacets = (
  fresh: MeasuredFacet[],
  previous: null | UserPersonalityDocument,
): {
  carried: PersonalityBigFiveFacet[];
  facets: MeasuredFacet[];
  floored: PersonalityBigFiveFacet[];
} => {
  const byFacet = new Map(
    (previous?.bigFive.facets ?? []).map((facet) => [facet.facet, facet] as const),
  );
  const carried: PersonalityBigFiveFacet[] = [];
  const floored: PersonalityBigFiveFacet[] = [];

  const facets = fresh.map((item): MeasuredFacet => {
    if (hasEvidenceContent(item.evidence)) return item;

    const prior = byFacet.get(item.facet);
    if (!prior) {
      floored.push(item.facet);
      return { ...item, score: UNSUPPORTED_FACET_SCORE };
    }

    carried.push(item.facet);
    return {
      confidence: prior.confidence,
      evidence: prior.evidence.map((evidenceItem) => ({ ...evidenceItem })),
      facet: item.facet,
      score: prior.score,
    };
  });

  return { carried, facets, floored };
};

/**
 * Applies rule 1 again after attribution: when a facet's quotations were all rejected as not
 * belonging to the user, the score is as unsupported as one the model wrote with no evidence.
 * The previous revision's score and evidence (or the midpoint when there is no previous revision)
 * replace it, and the affected facet is recorded under the `unattributed-evidence` metadata key.
 */
export const carryOverUnattributedFacets = (
  attributed: MeasuredFacet[],
  previous: null | UserPersonalityDocument,
  carriedOver: PersonalityFacetCarryOvers,
  unmeasured: PersonalityUnmeasuredFacets,
): MeasuredFacet[] => {
  const byFacet = new Map(
    (previous?.bigFive.facets ?? []).map((facet) => [facet.facet, facet] as const),
  );

  return attributed.map((item): MeasuredFacet => {
    if (hasEvidenceContent(item.evidence)) return item;

    const prior = byFacet.get(item.facet);
    if (!prior) {
      if (!unmeasured.facets.includes(item.facet)) {
        carriedOver['unattributed-evidence'].push(item.facet);
      }
      return { ...item, score: UNSUPPORTED_FACET_SCORE };
    }

    if (!carriedOver['no-evidence'].includes(item.facet)) {
      carriedOver['unattributed-evidence'].push(item.facet);
    }

    return {
      confidence: prior.confidence,
      evidence: prior.evidence.map((evidenceItem) => ({ ...evidenceItem })),
      facet: item.facet,
      score: prior.score,
    };
  });
};

/**
 * Applies the per-facet trend contract after attribution, so a quotation stripped as not belonging
 * to User can never justify a score change. One facet is decided as follows:
 *
 * 1. No quotation survives → rule 1, handled by `carryOverUnsupportedFacets` /
 *    `carryOverUnattributedFacets`: the previous score, confidence and evidence stand, and this
 *    resolver leaves the item exactly as it is.
 * 2. No previous revision (or no previous entry for this facet) → a first measurement: the model's
 *    score, confidence and evidence are adopted and counted. There is nothing to compare against,
 *    so the stated trend does not participate.
 * 3. `same` → the previous score, confidence and evidence are repeated. The round decided nothing,
 *    so it spends no quotation: whatever it merely re-read stays available to the round that does
 *    move the score.
 * 4. `higher` / `lower` with at least one fingerprint the facet has not counted → the model's score,
 *    confidence and evidence are adopted, and this round's fingerprints become counted.
 * 5. `higher` / `lower` whose quotations were all counted before → downgraded to `same` with a
 *    warning: one utterance may never move a facet score twice, however many rounds quote it.
 *
 * The dedupe baseline is `metadata.facetConfirmation`, authoritative for a facet as soon as it has
 * an entry there — even an empty window. The stored document's own evidence is a fallback for a
 * facet without an entry (a row written before this metadata existed), and it never runs for a
 * tracked facet, so an evicted fingerprint cannot return through the document.
 *
 * Every facet gets an entry in the returned state, so the next round can tell "tracked, nothing
 * spent" from "written before this window existed".
 */
export const resolveFacetTrends = (
  facets: MeasuredFacet[],
  previous: null | UserPersonalityDocument,
  previousFacetConfirmation: PersonalityFacetConfirmationState,
): {
  facetConfirmation: PersonalityFacetConfirmationState;
  facets: MeasuredFacet[];
  warnings: string[];
} => {
  const byFacet = new Map(
    (previous?.bigFive.facets ?? []).map((facet) => [facet.facet, facet] as const),
  );
  const facetConfirmation: PersonalityFacetConfirmationState = {};
  const warnings: string[] = [];

  /** The previous revision's facet verbatim: a held score moves nothing. */
  const carry = (facet: PersonalityBigFiveFacet, prior: MeasuredFacet): MeasuredFacet => ({
    confidence: prior.confidence,
    evidence: prior.evidence.map((item) => ({ ...item })),
    facet,
    score: prior.score,
  });

  const resolved = facets.map((item): MeasuredFacet => {
    const prior = byFacet.get(item.facet);
    const confirmed = previousFacetConfirmation[item.facet];
    const counted = mergeFacetCountedFingerprints(
      confirmed?.counted ?? [],
      confirmed ? [] : personalityEvidenceFingerprints(prior?.evidence ?? []),
    );
    facetConfirmation[item.facet] = { counted };

    // Rule 1 owns this item: it has no quotation this round, so no trend may move it.
    if (!hasEvidenceContent(item.evidence)) return item;

    // Rule 2: a first measurement is adopted as it stands; there is no stored score to compare.
    if (!prior) {
      facetConfirmation[item.facet] = {
        counted: mergeFacetCountedFingerprints(
          counted,
          personalityEvidenceFingerprints(item.evidence),
        ),
      };
      return item;
    }

    const trend = item.trend ?? 'same';

    // Rule 3: nothing was stated, so the previous reading stands and no quotation is spent.
    if (trend === 'same') return carry(item.facet, prior);

    const fresh = personalityEvidenceFingerprints(item.evidence);

    // Rule 5: the round claims a change with quotations it already counted.
    if (!fresh.some((fingerprint) => !counted.includes(fingerprint))) {
      warnings.push(
        `${item.facet}: trend ${trend} cited only quotations that were already counted for this ` +
          'facet, so it was read as same and the stored score, confidence and evidence were left ' +
          'unchanged.',
      );
      return carry(item.facet, prior);
    }

    // Rule 4: a new quotation supports the change, so the score may move and the quotation is spent.
    facetConfirmation[item.facet] = { counted: mergeFacetCountedFingerprints(counted, fresh) };
    return item;
  });

  return { facetConfirmation, facets: resolved, warnings };
};

/**
 * Names the items rule 1 touched, for the stored round's reasoning: the ones inherited from the
 * previous revision and the ones nothing measured, which sat at the unsupported floor.
 */
export const describeCarriedOver = (
  carriedOver: PersonalityFacetCarryOvers,
  unmeasured: PersonalityUnmeasuredFacets,
): string => {
  const describe = ({ facets }: PersonalityItemNames): string | null =>
    facets.length > 0 ? `Big Five facets ${facets.join(', ')}` : null;

  const noEvidence = describe({ facets: carriedOver['no-evidence'] });
  const unattributed = describe({ facets: carriedOver['unattributed-evidence'] });
  const floored = describe(unmeasured);
  const sentences = [
    noEvidence
      ? `Carried over from the previous revision because this round scored them without evidence: ${noEvidence}.`
      : null,
    unattributed
      ? `Carried over from the previous revision because attribution removed all their evidence: ${unattributed}.`
      : null,
    floored
      ? `Neither this round nor the previous revision measured ${floored}, so they stay at the unsupported facet floor (50).`
      : null,
  ].filter(Boolean);

  return sentences.length > 0
    ? sentences.join(' ')
    : 'Every scored item carries evidence from this round.';
};
