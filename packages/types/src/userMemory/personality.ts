/**
 * JSONB document and row shapes for the personality storage tables.
 *
 * These types describe the persisted personality contract only. The extraction
 * layer, injection into conversations, and any UI rendering are intentionally
 * outside this contract.
 */

export type PersonalityTraitRef = string;

export interface UserPersonalityEvidence {
  /** Activity reference when the quote came from a recorded activity. */
  activityRef?: string;
  capturedAt: Date;
  messageIds: string[];
  quote: string;
  /** Required reasoning chain: behavior / verbatim quote → why it supports this trait or facet. */
  rationale: string;
  sourceIds: string[];
  /** Trait path this quote supports, e.g. `mbti.dimensions.EI` or `bigFive.facets.O1`. */
  traitRef: PersonalityTraitRef;
  weight: number;
}

export type PersonalityCognitiveFunction = 'Fe' | 'Fi' | 'Ne' | 'Ni' | 'Se' | 'Si' | 'Te' | 'Ti';

export const PERSONALITY_COGNITIVE_FUNCTIONS: readonly PersonalityCognitiveFunction[] = [
  'Se',
  'Si',
  'Ne',
  'Ni',
  'Te',
  'Ti',
  'Fe',
  'Fi',
];

/** `X` marks a dimension an extraction round could not decide; see `PersonalityDimensionJudgement`. */
export const PERSONALITY_UNKNOWN_MBTI_LETTER = 'X';

export type PersonalityMbtiLetter = 'E' | 'I' | 'S' | 'N' | 'T' | 'F' | 'J' | 'P' | 'X';
export type PersonalityMbtiType =
  `${PersonalityMbtiLetter}${PersonalityMbtiLetter}${PersonalityMbtiLetter}${PersonalityMbtiLetter}`;

/** One MBTI dichotomy, named by its two poles in canonical position order. */
export type PersonalityDimensionKey = 'EI' | 'SN' | 'TF' | 'JP';

/** Canonical dimension order: the type's four letters, left to right. */
export const PERSONALITY_DIMENSION_KEYS = [
  'EI',
  'SN',
  'TF',
  'JP',
] as const satisfies readonly PersonalityDimensionKey[];

/** The two poles of each dichotomy, in the same order the key spells them (E/I, S/N, T/F, J/P). */
export const PERSONALITY_DIMENSION_POLES: Record<
  PersonalityDimensionKey,
  readonly [string, string]
> = {
  EI: ['E', 'I'],
  JP: ['J', 'P'],
  SN: ['S', 'N'],
  TF: ['T', 'F'],
};

/** The lean a round reports when its material does not decide the dimension. */
export const PERSONALITY_UNDETERMINED_LEAN = 'undetermined';

export type PersonalityDimensionClarity = 'clear' | 'weak' | 'undetermined';

/** How strongly a round's material supports its lean. */
export const PERSONALITY_DIMENSION_CLARITIES = [
  'clear',
  'weak',
  'undetermined',
] as const satisfies readonly PersonalityDimensionClarity[];

/** How strongly a stored judgement is pinned down across rounds, as opposed to one round's clarity. */
export type PersonalityDimensionStrength = 'stable' | 'tentative' | 'weak' | 'unknown';

/** The four dimension strengths, weakest first. */
export const PERSONALITY_DIMENSION_STRENGTHS = [
  'unknown',
  'weak',
  'tentative',
  'stable',
] as const satisfies readonly PersonalityDimensionStrength[];

/**
 * What this round says about a dimension relative to the previous revision's judgement.
 *
 * The accumulation fields (`clearRounds` / `strength`) are only ever changed by the trend the model
 * states here, never by `clarity` alone: repeating the same observation every hour must not read as
 * repeated confirmation.
 *
 * - `stronger`: new User material supports the dimension more than the previous revision did.
 * - `same`: this round adds nothing either way; it is the default and needs no quotation.
 * - `weaker`: new User material argues against the stored judgement.
 * - `new`: the previous revision held no judgement for this dimension (first revision, or `X`).
 */
export type PersonalityDimensionTrend = 'new' | 'same' | 'stronger' | 'weaker';

/** The four trends a Call B judgement may state. */
export const PERSONALITY_DIMENSION_TRENDS = [
  'stronger',
  'same',
  'weaker',
  'new',
] as const satisfies readonly PersonalityDimensionTrend[];

/**
 * Fingerprints of the quotations already counted towards one dimension's strength. `counted` is
 * chronological and capped at the most recent
 * {@link PERSONALITY_DIMENSION_CONFIRMATION_LIMIT} entries; a quotation whose fingerprint is
 * already here can never count as a second confirmation. The entry's presence is itself the
 * signal that this build counts the dimension: an empty `counted` list means nothing was spent
 * yet, which the resolution must not confuse with a row written before this window existed.
 */
export interface PersonalityDimensionConfirmation {
  counted: string[];
}

/** Per-dimension confirmation state, persisted as `profiles.metadata.confirmation`. */
export type PersonalityConfirmation = Partial<
  Record<PersonalityDimensionKey, PersonalityDimensionConfirmation>
>;

/**
 * How many quotation fingerprints one dimension keeps. The window only has to outlive the material
 * a round can still quote: a re-read of the same conversation always hits it, and dropping the
 * oldest entries cannot resurrect an already-counted quotation inside one material window.
 */
export const PERSONALITY_DIMENSION_CONFIRMATION_LIMIT = 40;

/**
 * What this round states about one Big Five facet relative to the previous revision's score for
 * that same facet. A facet score only moves on a stated trend supported by a quotation the facet
 * has not already counted, so re-reading the same conversation cannot drift it.
 *
 * - `higher` / `lower`: new User material justifies a higher / lower item score. Requires at least
 *   one quotation whose fingerprint is not already counted for the facet.
 * - `same`: this round adds nothing; the previous score, confidence and evidence are repeated and
 *   no quotation is spent. It is the default.
 */
export type PersonalityFacetTrend = 'higher' | 'lower' | 'same';

/** The three trends a Call A facet measurement may state. */
export const PERSONALITY_FACET_TRENDS = [
  'higher',
  'same',
  'lower',
] as const satisfies readonly PersonalityFacetTrend[];

/**
 * Fingerprints of the quotations already counted towards one facet's score. Same shape and same
 * meaning as {@link PersonalityDimensionConfirmation}, but tracked per facet: the accumulated
 * evidence behind a `higher` / `lower` score is a different question from a dimension's strength.
 */
export interface PersonalityFacetConfirmation {
  counted: string[];
}

/**
 * Per-facet confirmation state, persisted as `profiles.metadata.facetConfirmation`. It is kept
 * apart from `metadata.confirmation` (the MBTI window) so the two resolutions dedupe against
 * their own history only.
 */
export type PersonalityFacetConfirmationState = Partial<
  Record<PersonalityBigFiveFacet, PersonalityFacetConfirmation>
>;

/**
 * How many quotation fingerprints one facet keeps. Deliberately smaller than the dimension window:
 * a facet score is an item reading supported by a handful of quotations, not a judgement built up
 * over dozens of rounds. The trade-off is the same as the dimension window, only reached earlier —
 * once the window is full the oldest entry is dropped, so a much later round quoting that exact
 * original utterance again counts as one more new confirmation. Keeping it unbounded is not an
 * option: this metadata is JSONB re-read and re-written on every round, 30 facets at a time.
 */
export const PERSONALITY_FACET_CONFIRMATION_LIMIT = 10;

/**
 * How far into the conversation the personality material has been read, persisted as
 * `profiles.metadata.material`.
 *
 * It is a message-level cursor, not a window watermark: the next round reads only the messages
 * after it, so a message that has already been shown to the model is never shown again.
 *
 * - `cursorAt`/`cursorId` name the newest message the last round actually included. Everything at
 *   or before that point counts as processed, compared as the `(createdAt, id)` pair so two
 *   messages written in the same instant still order deterministically.
 * - `lastRunAt` is stamped after that round finished reading, never before it. It exists to catch a
 *   message that arrived late with an earlier `createdAt` (an import, a backfill, a writer with a
 *   skewed clock): such a row is behind the cursor but after the round that missed it, so
 *   `createdAt > lastRunAt` has to count as unprocessed as well. Because it is stamped after the
 *   read, a message that round actually included can never come back through this branch.
 */
export interface PersonalityMaterialCursor {
  /** ISO `createdAt` of the newest message the last round included. */
  cursorAt: null | string;
  /** Id of the newest message the last round included. */
  cursorId: null | string;
  /** ISO timestamp at which the last round finished reading its material. */
  lastRunAt: null | string;
}

/**
 * One stored cursor plus how much material the round that wrote it actually consumed.
 *
 * `newestMessageId`/`newestMessageAt` are the pre-cursor shape. They are read-only compatibility:
 * a row written by an older build names the newest message of its window, which is exactly a
 * cursor for that message and everything before it. They are never written again.
 */
export interface PersonalityMaterialWatermark extends PersonalityMaterialCursor {
  /** Messages the last round actually rendered. */
  count: number;
  /** @deprecated Legacy window watermark; read as a cursor, never written. */
  newestMessageAt?: null | string;
  /** @deprecated Legacy window watermark; read as a cursor, never written. */
  newestMessageId?: null | string;
}

/**
 * Reverse cursor for re-judging history with the v4 behavioural indicators, persisted as
 * `profiles.metadata.backfillCursor`.
 *
 * It is independent of `metadata.material`: `material` keeps advancing forward over new messages
 * while `backfillCursor` walks backwards through messages older than the moment the v4 ledger was
 * first introduced. `cursorAt`/`cursorId` name the oldest message already backfilled; the next
 * backfill batch reads strictly older than that `(createdAt, id)` pair. `exhausted` marks that the
 * beginning of the conversation has been reached, after which only forward rounds run.
 */
export interface PersonalityBackfillCursor {
  cursorAt: null | string;
  cursorId: null | string;
  exhausted: boolean;
}

/**
 * One round's judgement of one dichotomy. `lean` is one of the dimension's two poles or
 * `undetermined`; `clarity` says how strongly this round's material supports it.
 */
export interface PersonalityDimensionJudgement {
  clarity: PersonalityDimensionClarity;
  dimension: PersonalityDimensionKey;
  lean: string;
}

/**
 * The v3 strength fields a stored judgement carries. They are optional on the stored shape only
 * so a v2 document (and the extractor's transient round judgements) still typechecks while
 * `normalizePersonalityDocument` fills them on read and on write; a persisted v3 document always
 * has all three, which is what `StoredPersonalityDimensionJudgement` spells out.
 */
export interface PersonalityDimensionV3Fields {
  /** Consecutive rounds this lean has been reported `clear`; starts at 1 (or 0 when undetermined). */
  clearRounds?: number;
  /** Revision that moved this dimension's letter, or `null` when it never moved / is unknown. */
  lastChangedVersion?: number | null;
  /** `stable` only once clear rounds accumulate; a first `clear` read stays `tentative`. */
  strength?: PersonalityDimensionStrength;
}

/** One stored judgement in its v3 form, with every strength field present. */
export type StoredPersonalityDimensionJudgement = PersonalityDimensionJudgement &
  Required<PersonalityDimensionV3Fields>;

/**
 * Derives the v3 strength fields from `clarity`. This single mapping is used both when an old
 * document is read and when a fresh extraction is written, so the two paths can never drift apart:
 * `clear` starts `tentative` (it only becomes `stable` after repeated clear rounds, which is a
 * later round's job), `weak` reads `weak`, and `undetermined` reads `unknown` with zero clear
 * rounds. `lastChangedVersion` is `null` because neither path knows when a letter last moved.
 */
export const derivePersonalityDimensionStrength = (
  clarity: PersonalityDimensionClarity,
): Required<PersonalityDimensionV3Fields> => {
  if (clarity === 'clear')
    return { clearRounds: 1, lastChangedVersion: null, strength: 'tentative' };
  if (clarity === 'weak') return { clearRounds: 0, lastChangedVersion: null, strength: 'weak' };
  return { clearRounds: 0, lastChangedVersion: null, strength: 'unknown' };
};

/**
 * Rebuild per-dimension judgements from a legacy four-letter type.
 *
 * A document written before `mbti.dimensions` existed carries only `type`, so its letters are the
 * only per-dimension statement it holds. Each is read back as a `weak` judgement without claiming
 * an evidence strength the old data never recorded; `X` stays undetermined. An unusable type
 * returns no judgements and the caller decides how far to fall back.
 */
export const dimensionsFromLegacyType = (type: string): PersonalityDimensionJudgement[] => {
  const isPole = (dimension: PersonalityDimensionKey, letter: string): boolean =>
    PERSONALITY_DIMENSION_POLES[dimension].includes(letter);

  if (
    type.length !== PERSONALITY_DIMENSION_KEYS.length ||
    !PERSONALITY_DIMENSION_KEYS.every(
      (dimension, index) =>
        type[index] === PERSONALITY_UNKNOWN_MBTI_LETTER || isPole(dimension, type[index]),
    )
  ) {
    return [];
  }

  return PERSONALITY_DIMENSION_KEYS.map((dimension, index) => {
    const letter = type[index] as string;

    return letter === PERSONALITY_UNKNOWN_MBTI_LETTER
      ? { clarity: 'undetermined', dimension, lean: PERSONALITY_UNDETERMINED_LEAN }
      : { clarity: 'weak', dimension, lean: letter };
  });
};

/**
 * One stored MBTI judgement: this round's per-dimension decision plus the quotations behind it.
 * `evidence` is empty for a dimension the round left undetermined. The v3 strength fields are
 * optional on this shape so a v2 stored document still reads; `normalizePersonalityDocument`
 * fills them on every read, and newly extracted documents are written with them present.
 */
export interface UserPersonalityDimensionJudgement
  extends PersonalityDimensionJudgement, PersonalityDimensionV3Fields {
  evidence: UserPersonalityEvidence[];
}

export interface UserPersonalityMbti {
  /** One judgement per dichotomy, in `PERSONALITY_DIMENSION_KEYS` order. */
  dimensions: UserPersonalityDimensionJudgement[];
  /**
   * Four-letter MBTI type, one letter from each dichotomy (E/I, S/N, T/F, J/P). `X` at a position
   * means that dichotomy is undetermined in this revision. The letters are always the ones
   * `dimensions` reports; the type is assembled in code and never measured on its own.
   */
  type: PersonalityMbtiType;
}

export type PersonalityBigFiveDomain = 'A' | 'C' | 'E' | 'N' | 'O';

export const PERSONALITY_BIG_FIVE_DOMAINS: readonly PersonalityBigFiveDomain[] = [
  'O',
  'C',
  'E',
  'A',
  'N',
];

export type PersonalityBigFiveDomainLevel = 'high' | 'low' | 'medium';

export const PERSONALITY_BIG_FIVE_DOMAIN_LEVELS: readonly PersonalityBigFiveDomainLevel[] = [
  'low',
  'medium',
  'high',
];

export type PersonalityBigFiveFacet =
  | 'A1'
  | 'A2'
  | 'A3'
  | 'A4'
  | 'A5'
  | 'A6'
  | 'C1'
  | 'C2'
  | 'C3'
  | 'C4'
  | 'C5'
  | 'C6'
  | 'E1'
  | 'E2'
  | 'E3'
  | 'E4'
  | 'E5'
  | 'E6'
  | 'N1'
  | 'N2'
  | 'N3'
  | 'N4'
  | 'N5'
  | 'N6'
  | 'O1'
  | 'O2'
  | 'O3'
  | 'O4'
  | 'O5'
  | 'O6';

/**
 * Facet → domain ownership of the thirty IPIP-NEO facets.
 *
 * This map is the single declaration of the grouping. The ordered facet list below is read from
 * it, and every consumer that groups facets by domain (score derivation, conversation injection,
 * the profile page) resolves the domain here instead of re-deriving it from the facet id.
 */
export const PERSONALITY_FACET_DOMAINS: Record<PersonalityBigFiveFacet, PersonalityBigFiveDomain> =
  {
    O1: 'O',
    O2: 'O',
    O3: 'O',
    O4: 'O',
    O5: 'O',
    O6: 'O',
    C1: 'C',
    C2: 'C',
    C3: 'C',
    C4: 'C',
    C5: 'C',
    C6: 'C',
    E1: 'E',
    E2: 'E',
    E3: 'E',
    E4: 'E',
    E5: 'E',
    E6: 'E',
    A1: 'A',
    A2: 'A',
    A3: 'A',
    A4: 'A',
    A5: 'A',
    A6: 'A',
    N1: 'N',
    N2: 'N',
    N3: 'N',
    N4: 'N',
    N5: 'N',
    N6: 'N',
  };

/** Canonical facet order, grouped by domain through `PERSONALITY_FACET_DOMAINS`. */
export const PERSONALITY_BIG_FIVE_FACETS: readonly PersonalityBigFiveFacet[] = Object.keys(
  PERSONALITY_FACET_DOMAINS,
) as PersonalityBigFiveFacet[];

export type PersonalityBigFiveAspect =
  | 'A-Compassion'
  | 'A-Politeness'
  | 'C-Orderliness'
  | 'C-Productivity'
  | 'E-Assertiveness'
  | 'E-Enthusiasm'
  | 'N-Emotionality'
  | 'N-Withdrawal'
  | 'O-Intellect'
  | 'O-OpennessToExperience';

export const PERSONALITY_BIG_FIVE_ASPECTS: readonly PersonalityBigFiveAspect[] = [
  'O-Intellect',
  'O-OpennessToExperience',
  'C-Orderliness',
  'C-Productivity',
  'E-Assertiveness',
  'E-Enthusiasm',
  'A-Compassion',
  'A-Politeness',
  'N-Emotionality',
  'N-Withdrawal',
];

/**
 * Facet → aspect split of every Big Five domain: the six facets of a domain form two
 * three-facet aspects. The ten aspect names come from DeYoung, Quilty & Peterson (2007);
 * the facet membership below is this project's own even split, not that paper's NEO-PI-R
 * assignment. An aspect is always exactly half of its domain and its score is arithmetic,
 * not a second model judgement.
 */
export const PERSONALITY_ASPECT_FACETS: Record<
  PersonalityBigFiveAspect,
  readonly PersonalityBigFiveFacet[]
> = {
  'A-Compassion': ['A1', 'A2', 'A3'],
  'A-Politeness': ['A4', 'A5', 'A6'],
  'C-Orderliness': ['C1', 'C2', 'C3'],
  'C-Productivity': ['C4', 'C5', 'C6'],
  'E-Assertiveness': ['E1', 'E2', 'E3'],
  'E-Enthusiasm': ['E4', 'E5', 'E6'],
  'N-Emotionality': ['N1', 'N2', 'N3'],
  'N-Withdrawal': ['N4', 'N5', 'N6'],
  'O-Intellect': ['O1', 'O2', 'O5'],
  'O-OpennessToExperience': ['O3', 'O4', 'O6'],
};

/**
 * One domain of a pre-ledger revision. Kept for reading old rows: a revision written under the
 * behavioural-evidence ledger stores no facet, domain or aspect reading at all, so `score`/`level`
 * never have a new value and are never rendered as a reading.
 */
export interface UserPersonalityBigFiveDomainScore {
  confidence: number;
  domain: PersonalityBigFiveDomain;
  /** Band derived from `score` at extraction time: low < 40 ≤ medium < 60 ≤ high. */
  level: PersonalityBigFiveDomainLevel;
  score: number;
}

/**
 * One scored facet of a pre-ledger revision. Read-only legacy shape: a new revision carries an
 * empty facet list and its judgements live in `metadata.evidenceLedger`, where a facet's band is
 * derived on read instead of stored.
 */
export interface UserPersonalityBigFiveFacetScore {
  confidence: number;
  evidence: UserPersonalityEvidence[];
  facet: PersonalityBigFiveFacet;
  score: number;
}

/** DeYoung aspect scores; two aspects per OCEAN domain. Optional for older documents. */
export interface UserPersonalityBigFiveAspectScore {
  aspect: PersonalityBigFiveAspect;
  confidence: number;
  score: number;
}

/**
 * The Big Five block of a persisted document. A pre-ledger revision fills all three lists; a
 * ledger-based revision leaves them empty, because every reading is derived from the evidence
 * ledger and a stored score would become the next round's input again. Readers must treat an
 * empty list as "no stored reading", never as zero.
 */
export interface UserPersonalityBigFive {
  aspects?: UserPersonalityBigFiveAspectScore[];
  domains: UserPersonalityBigFiveDomainScore[];
  facets: UserPersonalityBigFiveFacetScore[];
}

/** Personality is persisted for later use, but is not injected in the send path yet. */
export type UserPersonalityState = 'persistent';

/**
 * Persisted personality document. Extraction provenance lives at row level:
 * `metadata.model` / `metadata.promptVersion` on both profile and history rows,
 * `source_ids` / `memory_ids` on history rows, and `captured_at` for the time.
 * There is no document-level sampling block; do not reintroduce one.
 */
export interface UserPersonalityDocument {
  bigFive: UserPersonalityBigFive;
  conclusion: string;
  /**
   * Persisted document shape version. Absent on documents written before v3 (no per-dimension
   * strength fields); extraction writes `3`. `normalizePersonalityDocument` stamps it on read
   * without ever writing the database.
   */
  documentVersion?: 3;
  mbti: UserPersonalityMbti;
}

/**
 * Brings a persisted personality document to the v3 shape on read. One place owns the downgrade:
 * a stored judgement without strength fields derives them from `clarity` through
 * `derivePersonalityDimensionStrength`, and a document without a dimension array at all is
 * rebuilt from its four-letter type through `dimensionsFromLegacyType` — the same fallback the
 * injection renderer and the profile page already use. A judgement that already carries all
 * three fields is kept verbatim, so a v3 document passes through unchanged.
 *
 * This is a read-side derivation only: it never writes the database, never backfills stored rows,
 * and never changes a judgement's `lean` or `clarity`, so `resolveTypeFromDimensions` sees
 * exactly the same input it did before. Calling it on an already-normalized document is a no-op.
 */
export const normalizePersonalityDocument = (
  document: UserPersonalityDocument,
): UserPersonalityDocument => {
  const stored = document.mbti.dimensions ?? [];
  const source: UserPersonalityDimensionJudgement[] =
    stored.length > 0
      ? stored
      : dimensionsFromLegacyType(document.mbti.type).map((judgement) => ({
          ...judgement,
          evidence: [],
        }));

  const dimensions = source.map((judgement) => {
    const hasV3Fields =
      judgement.strength !== undefined &&
      judgement.clearRounds !== undefined &&
      judgement.lastChangedVersion !== undefined;

    return hasV3Fields
      ? { ...judgement }
      : { ...judgement, ...derivePersonalityDimensionStrength(judgement.clarity) };
  });

  return {
    ...document,
    documentVersion: 3,
    mbti: { ...document.mbti, dimensions },
  };
};

export interface UserPersonalityProfileDiff {
  after?: unknown;
  before?: unknown;
  path: string;
}

/** Row of `user_personality_profiles` — the current personality profile of a user. */
export interface UserPersonalityProfile {
  accessedAt: Date;
  capturedAt: Date;
  createdAt: Date;
  document: UserPersonalityDocument;
  id: string;
  /**
   * Extraction metadata: `model` and `promptVersion` live here, one copy per row.
   * Sources / memories are represented by history `sourceIds` / `memoryIds`.
   */
  metadata: Record<string, unknown> | null;
  /**
   * Profile-table state column. 当前无运行时读取者，不参与 visibleMemoryState /
   * 对话注入，仅作未来接入的标记位。
   */
  state: string | null;
  updatedAt: Date;
  userId: string | null;
  version: number;
}

/** Insert shape of `UserPersonalityProfile`: required columns have no database default. */
export interface UserPersonalityProfileInsert {
  accessedAt?: Date;
  capturedAt?: Date;
  createdAt?: Date;
  document: UserPersonalityDocument;
  id?: string;
  metadata?: Record<string, unknown> | null;
  /** 当前无运行时读取者，不参与 visibleMemoryState / 对话注入，仅作未来接入的标记位。 */
  state?: string | null;
  updatedAt?: Date;
  userId?: string | null;
  version?: number;
}

/** Row of `user_personality_profile_histories` — one personality revision. */
export interface UserPersonalityProfileHistory {
  accessedAt: Date;
  capturedAt: Date;
  createdAt: Date;
  diff: UserPersonalityProfileDiff[] | null;
  document: UserPersonalityDocument;
  editedBy: string | null;
  id: string;
  memoryIds: string[] | null;
  /**
   * Extraction metadata: this history row stores its own `model` and
   * `promptVersion`; sources / memories use `sourceIds` / `memoryIds`.
   */
  metadata: Record<string, unknown> | null;
  nextVersion: number | null;
  previousVersion: number | null;
  profileId: string | null;
  reasoning: string | null;
  sourceIds: string[] | null;
  updatedAt: Date;
  userId: string | null;
}

/** Insert shape of `UserPersonalityProfileHistory`: required columns have no database default. */
export interface UserPersonalityProfileHistoryInsert {
  accessedAt?: Date;
  capturedAt?: Date;
  createdAt?: Date;
  diff?: UserPersonalityProfileDiff[] | null;
  document: UserPersonalityDocument;
  editedBy?: string | null;
  id?: string;
  memoryIds?: string[] | null;
  metadata?: Record<string, unknown> | null;
  nextVersion?: number | null;
  previousVersion?: number | null;
  profileId?: string | null;
  reasoning?: string | null;
  sourceIds?: string[] | null;
  updatedAt?: Date;
  userId?: string | null;
}
