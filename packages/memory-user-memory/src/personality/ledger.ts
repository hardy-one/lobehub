import type {
  PersonalityBigFiveFacet,
  PersonalityDowngradeReason,
  PersonalityEvidenceLedger,
  PersonalityIndicatorCode,
  PersonalityIndicatorJudgement,
  PersonalityIndicatorPolarity,
  PersonalityLedgerRollupEntry,
  PersonalityLedgerWindow,
  PersonalityLedgerWindowFailure,
  PersonalityQuoteCheck,
} from '@lobechat/types';
import {
  PERSONALITY_BIG_FIVE_FACETS,
  PERSONALITY_INDICATOR_SET_VERSION,
  PERSONALITY_LEDGER_ROLLED_WINDOW_LIMIT,
  PERSONALITY_LEDGER_VERSION,
  PERSONALITY_LEDGER_WINDOW_LIMIT,
} from '@lobechat/types';

import {
  facetOfIndicator,
  PERSONALITY_INDICATOR_BY_ID,
  PERSONALITY_INDICATOR_IDS,
} from './indicators';
import type { PersonalityMaterialMessage, PersonalityWindow } from './windows';

/** One judgement as the model reports it, before it is checked against the material. */
export interface PersonalityIndicatorJudgementDraft {
  code: PersonalityIndicatorCode;
  indicatorId: string;
  messageId?: string;
  quote?: string;
  rationale?: string;
  sourceId?: string;
}

/** Quotation storage bound. Longer text is cut for storage; verification always uses the whole one. */
export const PERSONALITY_QUOTE_STORAGE_LIMIT = 400;

/**
 * Folds the whitespace of a quotation and of the source text the same way before comparing them.
 * Nothing else is normalized: no rewording, no fuzzy match and no edit distance, because a quotation
 * that needs any of those is not the text the user wrote.
 */
export const normalizePersonalityQuoteText = (text: string): string =>
  text.trim().replaceAll(/\s+/g, ' ');

/** Which way a judgement pushes when a facet is derived. */
export const polarityForCode = (
  code: PersonalityIndicatorCode,
): PersonalityIndicatorPolarity | null =>
  code === 'hit' ? 'marker' : code === 'miss' ? 'counter' : null;

const exampleQuotes = (indicatorId: string): string[] => {
  const indicator = PERSONALITY_INDICATOR_BY_ID.get(indicatorId);
  if (!indicator) return [];

  return [indicator.positiveExample, indicator.negativeExample].map((text) =>
    normalizePersonalityQuoteText(text.replaceAll(/[「」『』——]/g, '')),
  );
};

export interface QuoteVerificationResult {
  code: PersonalityIndicatorCode;
  downgradeReason?: PersonalityDowngradeReason;
  quoteCheck?: PersonalityQuoteCheck;
}

/**
 * Machine check of a `hit` quotation, run before the judgement is written.
 *
 * A hit claims that a specific utterance shows a specific behaviour. The claim is only usable if
 * the quoted text can be located in the message it cites, so this function is the contract, not a
 * prompt rule: an unlocatable quotation is demoted to `pending` with the reason kept, and its
 * original text stays in the ledger for auditing. It never rewrites the quotation to make it match
 * and never turns the failure into a `miss` — "could not locate" is not "the behaviour was absent".
 */
export const verifyIndicatorQuotation = (params: {
  draft: PersonalityIndicatorJudgementDraft;
  /** Messages of the window being judged. */
  windowMessages: readonly PersonalityMaterialMessage[];
  /** Every message of the round, used to tell "another window" apart from "nowhere". */
  roundMessages?: readonly PersonalityMaterialMessage[];
}): QuoteVerificationResult => {
  const { draft } = params;
  if (draft.code !== 'hit') return { code: draft.code };

  const quote = draft.quote?.trim() ?? '';
  if (!quote || !draft.messageId)
    return { code: 'pending', downgradeReason: 'quote-not-found-in-source' };

  const inWindow = params.windowMessages.find((message) => message.id === draft.messageId);
  if (!inWindow) {
    const elsewhere = (params.roundMessages ?? []).find(
      (message) => message.id === draft.messageId,
    );

    return {
      code: 'pending',
      downgradeReason: elsewhere ? 'quote-from-other-window' : 'quote-not-found-in-source',
    };
  }

  if (inWindow.role !== 'user') {
    return { code: 'pending', downgradeReason: 'quote-not-user-authored' };
  }

  const normalizedQuote = normalizePersonalityQuoteText(quote.replaceAll(/[「」『』——]/g, ''));
  if (exampleQuotes(draft.indicatorId).includes(normalizedQuote)) {
    return {
      code: 'pending',
      downgradeReason: 'quote-from-indicator-example',
      quoteCheck: 'failed',
    };
  }

  const normalizedSource = normalizePersonalityQuoteText(inWindow.content);
  if (inWindow.content.includes(quote)) return { code: 'hit', quoteCheck: 'exact' };
  if (normalizedSource.includes(normalizePersonalityQuoteText(quote))) {
    return { code: 'hit', quoteCheck: 'normalized' };
  }

  return { code: 'pending', downgradeReason: 'quote-not-found-in-source', quoteCheck: 'failed' };
};

/** Cuts a verified quotation to the storage bound, marking the cut so a reader knows it is partial. */
const toStoredQuote = (quote: undefined | string): { quote?: string; truncated?: boolean } => {
  if (!quote) return {};
  if (quote.length <= PERSONALITY_QUOTE_STORAGE_LIMIT) return { quote };

  return { quote: quote.slice(0, PERSONALITY_QUOTE_STORAGE_LIMIT), truncated: true };
};

/**
 * Builds one ledger entry from a draft. The `facet` is derived from the indicator id, never taken
 * from the model, so an entry and its facet can never disagree.
 */
export const buildIndicatorJudgement = (params: {
  coderId?: string;
  collectedAt: string;
  draft: PersonalityIndicatorJudgementDraft;
  roundMessages?: readonly PersonalityMaterialMessage[];
  supersedes?: string;
  windowMessages: readonly PersonalityMaterialMessage[];
  windowId: string;
}): PersonalityIndicatorJudgement => {
  const facet = facetOfIndicator(params.draft.indicatorId);
  if (!facet) {
    throw new RangeError(`Unknown personality indicator id ${params.draft.indicatorId}.`);
  }

  const verification = verifyIndicatorQuotation({
    draft: params.draft,
    roundMessages: params.roundMessages,
    windowMessages: params.windowMessages,
  });

  // The cited message is the authority for the source id: the model may leave it out, and it may
  // not name a topic the quotation does not belong to.
  const cited = params.draft.messageId
    ? params.windowMessages.find((message) => message.id === params.draft.messageId)
    : undefined;
  // A demoted hit keeps its quotation and message id for auditing: the next reviewer has to be
  // able to see what the model claimed and why the check refused it.
  const stored = toStoredQuote(params.draft.quote);

  return {
    ...stored,
    ...(params.coderId ? { coderId: params.coderId } : {}),
    code: verification.code,
    collectedAt: params.collectedAt,
    ...(verification.downgradeReason ? { downgradeReason: verification.downgradeReason } : {}),
    facet,
    indicatorId: params.draft.indicatorId,
    indicatorSetVersion: PERSONALITY_INDICATOR_SET_VERSION,
    ...(params.draft.messageId ? { messageId: params.draft.messageId } : {}),
    polarity: polarityForCode(verification.code),
    ...(verification.quoteCheck ? { quoteCheck: verification.quoteCheck } : {}),
    ...(params.draft.rationale?.trim() ? { rationale: params.draft.rationale.trim() } : {}),
    ...(cited?.sourceId || params.draft.sourceId
      ? { sourceId: cited?.sourceId ?? params.draft.sourceId }
      : {}),
    ...(params.supersedes ? { supersedes: params.supersedes } : {}),
    windowId: params.windowId,
  };
};

/** Which indicator ids one window answer failed to cover exactly once. */
export interface IndicatorCoverageCheck {
  duplicates: string[];
  missing: string[];
  unknown: string[];
}

/**
 * Checks that an answer names every indicator of the set exactly once. Kept separate from
 * `buildLedgerWindow` so a caller can tell which ids are missing (to ask for them again) before it
 * decides whether the window is usable at all.
 */
export const checkIndicatorCoverage = (
  drafts: readonly PersonalityIndicatorJudgementDraft[],
): IndicatorCoverageCheck => {
  const seen = new Set<string>();
  const duplicates: string[] = [];

  for (const draft of drafts) {
    if (seen.has(draft.indicatorId)) duplicates.push(draft.indicatorId);
    seen.add(draft.indicatorId);
  }

  return {
    duplicates,
    missing: PERSONALITY_INDICATOR_IDS.filter((id) => !seen.has(id)),
    unknown: [...seen].filter((id) => !PERSONALITY_INDICATOR_BY_ID.has(id)),
  };
};

export const isIndicatorCoverageComplete = (check: IndicatorCoverageCheck): boolean =>
  check.duplicates.length === 0 && check.missing.length === 0 && check.unknown.length === 0;

/**
 * Turns one window's drafts into a ledger window.
 *
 * The judgement must cover the whole indicator set exactly once: a window missing an indicator, or
 * naming one twice or naming an id the set does not contain, is rejected as a whole. That is the
 * strict key set the old facet contract applied to its thirty facets, carried over unchanged — a
 * partial window would silently shrink a facet's coverage, which is a derived reading.
 */
export const buildLedgerWindow = (params: {
  coderId?: string;
  collectedAt: string;
  drafts: readonly PersonalityIndicatorJudgementDraft[];
  previous?: PersonalityEvidenceLedger | null;
  roundMessages?: readonly PersonalityMaterialMessage[];
  window: PersonalityWindow;
}): PersonalityLedgerWindow => {
  const coverage = checkIndicatorCoverage(params.drafts);
  if (!isIndicatorCoverageComplete(coverage)) {
    throw new RangeError(
      `Personality window judgements must cover each of the ${PERSONALITY_INDICATOR_IDS.length} ` +
        `indicators exactly once; duplicate: [${coverage.duplicates.join(', ')}], unknown: [${[
          ...coverage.unknown,
        ].join(', ')}], missing: [${coverage.missing.join(', ')}].`,
    );
  }

  const previousEntries = new Map(
    (
      params.previous?.windows.find((item) => item.windowId === params.window.windowId)?.entries ??
      []
    ).map((entry) => [entry.indicatorId, entry] as const),
  );

  const byId = new Map(params.drafts.map((draft) => [draft.indicatorId, draft] as const));
  const entries = PERSONALITY_INDICATOR_IDS.map((indicatorId) => {
    const draft = byId.get(indicatorId) as PersonalityIndicatorJudgementDraft;

    return buildIndicatorJudgement({
      coderId: params.coderId,
      collectedAt: params.collectedAt,
      draft,
      roundMessages: params.roundMessages,
      supersedes: previousEntries.get(indicatorId)?.collectedAt,
      windowId: params.window.windowId,
      windowMessages: params.window.messages,
    });
  });

  return {
    collectedAt: params.collectedAt,
    ...(params.window.extended ? { extended: true } : {}),
    entries,
    firstMessageId: params.window.messages[0]?.id ?? null,
    indicatorSetVersion: PERSONALITY_INDICATOR_SET_VERSION,
    lastMessageId: params.window.messages.at(-1)?.id ?? null,
    messageIds: params.window.messages.map((message) => message.id),
    ...(params.window.partial ? { partial: true } : {}),
    sourceIds: [
      ...new Set(
        params.window.messages
          .map((message) => message.sourceId)
          .filter((id): id is string => Boolean(id)),
      ),
    ],
    windowId: params.window.windowId,
  };
};

/** An empty ledger for the first round of a profile. */
export const emptyPersonalityEvidenceLedger = (): PersonalityEvidenceLedger => ({
  indicatorSetVersion: PERSONALITY_INDICATOR_SET_VERSION,
  rolledWindowIds: [],
  rollup: {},
  version: PERSONALITY_LEDGER_VERSION,
  windows: [],
});

const cloneRollup = (
  rollup: Record<string, PersonalityLedgerRollupEntry>,
): Record<string, PersonalityLedgerRollupEntry> =>
  Object.fromEntries(
    Object.entries(rollup).map(([indicatorId, entry]) => [indicatorId, { ...entry }]),
  );

const countField = (code: PersonalityIndicatorCode): 'hit' | 'miss' | 'nA' | 'pending' =>
  code === 'hit' ? 'hit' : code === 'miss' ? 'miss' : code === 'n/a' ? 'nA' : 'pending';

const isEarlier = (candidate: string, reference: string): boolean =>
  Date.parse(candidate) < Date.parse(reference);

const isLater = (candidate: string, reference: string): boolean =>
  Date.parse(candidate) > Date.parse(reference);

const addWindowToRollup = (
  rollup: Record<string, PersonalityLedgerRollupEntry>,
  window: PersonalityLedgerWindow,
): void => {
  for (const entry of window.entries) {
    const current = rollup[entry.indicatorId] ?? {
      firstSeenAt: entry.collectedAt,
      hit: 0,
      lastSeenAt: entry.collectedAt,
      miss: 0,
      nA: 0,
      pending: 0,
    };
    const field = countField(entry.code);
    current[field] += 1;
    if (isEarlier(entry.collectedAt, current.firstSeenAt)) current.firstSeenAt = entry.collectedAt;
    if (isLater(entry.collectedAt, current.lastSeenAt)) current.lastSeenAt = entry.collectedAt;
    rollup[entry.indicatorId] = current;
  }
};
/**
 * Appends one window and keeps the ledger bounded.
 *
 * The newest `windowLimit` windows keep their per-indicator entries, quotations included. Anything
 * older is folded into `rollup`: four counts and two timestamps per indicator, which is enough to
 * recompute every reading while dropping the window grain and the quotations. The ledger has no
 * field that grows with history: `windows` is capped at `windowLimit`, and `rollup` has at most one
 * entry per indicator (30 entries, four counts each).
 *
 * A window id that already exists is replaced rather than duplicated, so re-judging the same
 * retained window (a review pass) keeps one record per `(indicatorId, windowId)`; the replaced
 * record's timestamp is carried on the new entry as `supersedes`.
 *
 * A window already folded into `rollup` is identified by its id in `rolledWindowIds`, which is
 * bounded by `PERSONALITY_LEDGER_ROLLED_WINDOW_LIMIT` in FIFO order, which covers one full batch. Re-judging it (for example a manual replay) is
 * discarded defensively and recorded as `lastWindowFailure`, so the rolled-up counts are never
 * doubled regardless of the new timestamp.
 */
export const appendLedgerWindow = (
  ledger: PersonalityEvidenceLedger,
  window: PersonalityLedgerWindow,
  options: { windowLimit?: number } = {},
): PersonalityEvidenceLedger => {
  const limit = options.windowLimit ?? PERSONALITY_LEDGER_WINDOW_LIMIT;
  const isRetained = ledger.windows.some((item) => item.windowId === window.windowId);
  const rolledWindowIds = ledger.rolledWindowIds ?? [];

  if (!isRetained && rolledWindowIds.includes(window.windowId)) {
    return {
      ...ledger,
      lastWindowFailure: {
        collectedAt: window.collectedAt,
        duplicateIndicators: [],
        missingIndicators: [],
        reason: `Window ${window.windowId} was already folded into rollup; re-judgement discarded to avoid double counting.`,
        windowId: window.windowId,
      },
    };
  }

  const rollup = cloneRollup(ledger.rollup);
  const merged = [
    ...ledger.windows.filter((item) => item.windowId !== window.windowId),
    window,
  ].sort((a, b) => Date.parse(a.collectedAt) - Date.parse(b.collectedAt));
  const windows = merged.slice(-limit);
  const dropped = merged.slice(0, Math.max(0, merged.length - limit));
  for (const item of dropped) addWindowToRollup(rollup, item);

  const nextRolledWindowIds = [...rolledWindowIds, ...dropped.map((item) => item.windowId)].slice(
    -PERSONALITY_LEDGER_ROLLED_WINDOW_LIMIT,
  );

  return {
    ...ledger,
    indicatorSetVersion: PERSONALITY_INDICATOR_SET_VERSION,
    rolledWindowIds: nextRolledWindowIds,
    rollup,
    windows,
  };
};

/**
 * Records one rejected window as the ledger's single audit entry.
 *
 * A failed window has no entries, so it can never enter a facet's counts or a hit-rate denominator
 * and can never be mistaken for a window whose opportunities did not hold (`n/a`). A newer failure
 * overwrites the previous one; the record never accumulates. The cursor is not affected: the window
 * is simply discarded.
 */
export const recordWindowFailure = (
  ledger: PersonalityEvidenceLedger,
  failure: PersonalityLedgerWindowFailure,
): PersonalityEvidenceLedger => ({
  ...ledger,
  lastWindowFailure: failure,
});
/** Whether the round may extend the stored ledger under its current reading contract. */
export const isLedgerVersionCompatible = (
  ledger: null | undefined | PersonalityEvidenceLedger,
): boolean =>
  ledger?.indicatorSetVersion === PERSONALITY_INDICATOR_SET_VERSION &&
  ledger.version === PERSONALITY_LEDGER_VERSION;

const readString = (value: unknown): null | string =>
  typeof value === 'string' && value.length > 0 ? value : null;

const isCode = (value: unknown): value is PersonalityIndicatorCode =>
  value === 'hit' || value === 'miss' || value === 'n/a' || value === 'pending';

const DOWNGRADE_REASONS: readonly PersonalityDowngradeReason[] = [
  'quote-from-indicator-example',
  'quote-from-other-window',
  'quote-not-found-in-source',
  'quote-not-user-authored',
];

const isDowngradeReason = (value: unknown): value is PersonalityDowngradeReason =>
  DOWNGRADE_REASONS.includes(value as PersonalityDowngradeReason);

const isInterval = (value: unknown): value is [number, number] =>
  Array.isArray(value) &&
  value.length === 2 &&
  value.every((item) => typeof item === 'number' && item >= 0 && item <= 1);

const readEntry = (value: unknown, windowId: string): null | PersonalityIndicatorJudgement => {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return null;
  const source = value as Record<string, unknown>;
  const indicatorId = readString(source.indicatorId);
  const facet = indicatorId ? facetOfIndicator(indicatorId) : null;
  const code = source.code;
  if (!indicatorId || !facet || !isCode(code)) return null;

  const storedQuote = readString(source.quote);
  const messageId = readString(source.messageId);
  const sourceId = readString(source.sourceId);
  const collectedAt = readString(source.collectedAt);
  if (!collectedAt) return null;

  return {
    code,
    ...(readString(source.coderId) ? { coderId: readString(source.coderId) as string } : {}),
    collectedAt,
    ...(isDowngradeReason(source.downgradeReason)
      ? { downgradeReason: source.downgradeReason }
      : {}),
    facet,
    indicatorId,
    indicatorSetVersion:
      readString(source.indicatorSetVersion) ?? PERSONALITY_INDICATOR_SET_VERSION,
    ...(messageId ? { messageId } : {}),
    polarity: polarityForCode(code),
    ...(storedQuote ? { quote: storedQuote } : {}),
    ...(source.quoteCheck === 'exact' ||
    source.quoteCheck === 'normalized' ||
    source.quoteCheck === 'failed'
      ? { quoteCheck: source.quoteCheck }
      : {}),
    ...(readString(source.rationale) ? { rationale: readString(source.rationale) as string } : {}),
    ...(sourceId ? { sourceId } : {}),
    ...(readString(source.supersedes)
      ? { supersedes: readString(source.supersedes) as string }
      : {}),
    ...(source.truncated === true ? { truncated: true } : {}),
    windowId,
  };
};

const readIndicatorIds = (value: unknown): string[] =>
  Array.isArray(value) ? value.filter((item): item is string => typeof item === 'string') : [];

const readWindowFailure = (value: unknown): null | PersonalityLedgerWindowFailure => {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return null;
  const source = value as Record<string, unknown>;
  const windowId = readString(source.windowId);
  const collectedAt = readString(source.collectedAt);
  const reason = readString(source.reason);
  if (!windowId || !collectedAt || !reason) return null;

  return {
    collectedAt,
    duplicateIndicators: readIndicatorIds(source.duplicateIndicators),
    missingIndicators: readIndicatorIds(source.missingIndicators),
    reason,
    windowId,
  };
};
/**
 * Reads `metadata.evidenceLedger` defensively: it is a JSONB column, so a row written by another
 * build, or hand-edited, must not break a round or a page. Unknown indicator ids, malformed entries
 * and unusable windows are dropped rather than trusted; an entry whose `facet` disagrees with its
 * id is re-derived from the id instead of being rejected, because the id is the machine-checkable
 * key. Nothing is ever backfilled into the ledger from legacy fields.
 */
export const readPersonalityEvidenceLedger = (value: unknown): null | PersonalityEvidenceLedger => {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return null;
  const source = value as Record<string, unknown>;
  if (!Array.isArray(source.windows)) return null;

  const windows: PersonalityLedgerWindow[] = [];
  for (const rawWindow of source.windows) {
    if (!rawWindow || typeof rawWindow !== 'object' || Array.isArray(rawWindow)) continue;
    const item = rawWindow as Record<string, unknown>;
    const windowId = readString(item.windowId);
    const collectedAt = readString(item.collectedAt);
    if (!windowId || !collectedAt || !Array.isArray(item.entries)) continue;

    const entries = item.entries
      .map((entry) => readEntry(entry, windowId))
      .filter((entry): entry is PersonalityIndicatorJudgement => entry !== null);
    if (entries.length === 0) continue;

    windows.push({
      collectedAt,
      ...(item.extended === true ? { extended: true } : {}),
      entries,
      firstMessageId: readString(item.firstMessageId),
      indicatorSetVersion:
        readString(item.indicatorSetVersion) ?? PERSONALITY_INDICATOR_SET_VERSION,
      lastMessageId: readString(item.lastMessageId),
      messageIds: Array.isArray(item.messageIds)
        ? item.messageIds.filter((id): id is string => typeof id === 'string')
        : [],
      ...(item.notRejudged === true ? { notRejudged: true } : {}),
      ...(item.partial === true ? { partial: true } : {}),
      sourceIds: Array.isArray(item.sourceIds)
        ? item.sourceIds.filter((id): id is string => typeof id === 'string')
        : [],
      windowId,
    });
  }

  const rollup: Record<string, PersonalityLedgerRollupEntry> = {};
  if (source.rollup && typeof source.rollup === 'object' && !Array.isArray(source.rollup)) {
    for (const [indicatorId, raw] of Object.entries(source.rollup as Record<string, unknown>)) {
      if (!PERSONALITY_INDICATOR_BY_ID.has(indicatorId)) continue;
      if (!raw || typeof raw !== 'object' || Array.isArray(raw)) continue;
      const entry = raw as Record<string, unknown>;
      const count = (key: string) =>
        typeof entry[key] === 'number' && Number.isFinite(entry[key] as number)
          ? Math.max(0, entry[key] as number)
          : 0;
      rollup[indicatorId] = {
        firstSeenAt: readString(entry.firstSeenAt) ?? '',
        hit: count('hit'),
        lastSeenAt: readString(entry.lastSeenAt) ?? '',
        miss: count('miss'),
        nA: count('nA'),
        pending: count('pending'),
      };
    }
  }

  const frozen: PersonalityEvidenceLedger['frozen'] = {};
  if (source.frozen && typeof source.frozen === 'object' && !Array.isArray(source.frozen)) {
    for (const [facet, raw] of Object.entries(source.frozen as Record<string, unknown>)) {
      if (!raw || typeof raw !== 'object' || Array.isArray(raw)) continue;
      const entry = raw as Record<string, unknown>;
      const interval = entry.interval;
      if (
        !Array.isArray(interval) ||
        interval.length !== 2 ||
        !interval.every((value) => typeof value === 'number')
      ) {
        continue;
      }
      frozen[facet as PersonalityBigFiveFacet] = {
        answeredIndicators:
          typeof entry.answeredIndicators === 'number' ? entry.answeredIndicators : 0,
        atVersion: typeof entry.atVersion === 'number' ? entry.atVersion : 0,
        collectedAt: readString(entry.collectedAt) ?? '',
        indicatorSetVersion:
          readString(entry.indicatorSetVersion) ?? PERSONALITY_INDICATOR_SET_VERSION,
        interval: [interval[0] as number, interval[1] as number],
        n: typeof entry.n === 'number' ? entry.n : 0,
        ...(isInterval(entry.previousInterval) ? { previousInterval: entry.previousInterval } : {}),
        ...(typeof entry.previousN === 'number' ? { previousN: entry.previousN } : {}),
        ...(readString(entry.revisedAt)
          ? { revisedAt: readString(entry.revisedAt) as string }
          : {}),
        ...(readString(entry.revisionReason)
          ? { revisionReason: readString(entry.revisionReason) as string }
          : {}),
        totalIndicators: typeof entry.totalIndicators === 'number' ? entry.totalIndicators : 0,
      };
    }
  }
  const facetIntervals: NonNullable<PersonalityEvidenceLedger['facetIntervals']> = {};
  if (
    source.facetIntervals &&
    typeof source.facetIntervals === 'object' &&
    !Array.isArray(source.facetIntervals)
  ) {
    for (const [facet, raw] of Object.entries(source.facetIntervals as Record<string, unknown>)) {
      if (!PERSONALITY_BIG_FIVE_FACETS.includes(facet as PersonalityBigFiveFacet)) continue;
      if (!raw || typeof raw !== 'object' || Array.isArray(raw)) continue;
      const entry = raw as Record<string, unknown>;
      if (!isInterval(entry.interval) || entry.interval[0] > entry.interval[1]) continue;
      const readCount = (key: string): { [key: string]: number } | {} => {
        const value = entry[key];
        return typeof value === 'number' && Number.isFinite(value) && value >= 0
          ? { [key]: Math.floor(value) }
          : {};
      };
      facetIntervals[facet as PersonalityBigFiveFacet] = {
        ...readCount('hit'),
        ...readCount('miss'),
        ...readCount('nA'),
        ...readCount('pending'),
        atVersion: typeof entry.atVersion === 'number' ? entry.atVersion : 0,
        interval: entry.interval,
        n: typeof entry.n === 'number' ? entry.n : 0,
      };
    }
  }
  const lastWindowFailure = readWindowFailure(source.lastWindowFailure);
  const rolledWindowIds = [...new Set(readIndicatorIds(source.rolledWindowIds))].slice(
    -PERSONALITY_LEDGER_ROLLED_WINDOW_LIMIT,
  );

  return {
    ...(lastWindowFailure ? { lastWindowFailure } : {}),
    ...(Object.keys(facetIntervals).length > 0 ? { facetIntervals } : {}),
    ...(Object.keys(frozen).length > 0 ? { frozen } : {}),
    indicatorSetVersion:
      readString(source.indicatorSetVersion) ?? PERSONALITY_INDICATOR_SET_VERSION,
    ...(Array.isArray(source.legacyConsumedMessages)
      ? {
          legacyConsumedMessages: source.legacyConsumedMessages.filter(
            (item): item is string => typeof item === 'string',
          ),
        }
      : {}),
    rolledWindowIds,
    rollup,
    version: PERSONALITY_LEDGER_VERSION,
    windows,
  };
};
