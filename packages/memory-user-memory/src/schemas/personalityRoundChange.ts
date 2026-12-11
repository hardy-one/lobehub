import type { UserPersonalityDocument } from '@lobechat/types';
import { PERSONALITY_DIMENSION_KEYS } from '@lobechat/types';

import { personalityEvidenceFingerprints } from './personalityConfirmation';

/** One item that differs between two revisions, named for a log line. */
export interface PersonalityRoundChange {
  /** `dimension:EI.strength`, `bigFive.facets.O1.score`, … */
  item: string;
  next: string;
  previous: string;
}

export interface PersonalityRoundComparison {
  changes: PersonalityRoundChange[];
  /** `true` when no comparison item differs, so the round produced nothing new to store. */
  unchanged: boolean;
}

const asText = (value: unknown): string => (value === undefined ? 'undefined' : String(value));

const fingerprintsOf = (evidence: readonly { messageIds: string[]; quote: string }[]): string =>
  personalityEvidenceFingerprints(evidence).join(',');

/**
 * Compares two revisions on exactly the fields an unchanged round must reproduce: the four
 * dimensions' `lean` / `strength` / `clearRounds`, the 30 Big Five facet scores, and every facet's
 * quotation fingerprints.
 *
 * Nothing else is compared, and deliberately so: a rewritten conclusion, a re-worded rationale or a
 * different `confidence` does not make a new revision worth its own version number, while a moved
 * letter, a moved strength or a new quote does. The comparison is exact — there is no tolerance
 * band, because a band is a second, hidden judgement about what "the same" means.
 *
 * A revision written before the v3 strength fields existed therefore always compares as changed:
 * writing them is itself the update.
 */
export const comparePersonalityRounds = (
  previous: UserPersonalityDocument,
  next: UserPersonalityDocument,
): PersonalityRoundComparison => {
  const changes: PersonalityRoundChange[] = [];
  const record = (item: string, before: unknown, after: unknown) => {
    if (asText(before) === asText(after)) return;
    changes.push({ item, next: asText(after), previous: asText(before) });
  };

  for (const dimension of PERSONALITY_DIMENSION_KEYS) {
    const before = (previous.mbti.dimensions ?? []).find((item) => item.dimension === dimension);
    const after = (next.mbti.dimensions ?? []).find((item) => item.dimension === dimension);

    record(`dimension:${dimension}.lean`, before?.lean, after?.lean);
    record(`dimension:${dimension}.strength`, before?.strength, after?.strength);
    record(`dimension:${dimension}.clearRounds`, before?.clearRounds, after?.clearRounds);
  }

  const previousFacets = new Map(previous.bigFive.facets.map((facet) => [facet.facet, facet]));
  for (const facet of next.bigFive.facets) {
    const before = previousFacets.get(facet.facet);
    record(`bigFive.facets.${facet.facet}.score`, before?.score, facet.score);
    record(
      `bigFive.facets.${facet.facet}.evidence`,
      fingerprintsOf(before?.evidence ?? []),
      fingerprintsOf(facet.evidence),
    );
  }

  return { changes, unchanged: changes.length === 0 };
};

/** Whether a round reproduced the previous revision exactly, so only its metadata may move. */
export const isUnchangedPersonalityRound = (
  previous: UserPersonalityDocument,
  next: UserPersonalityDocument,
): boolean => comparePersonalityRounds(previous, next).unchanged;
