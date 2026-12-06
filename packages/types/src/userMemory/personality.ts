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
  /** Trait path this quote supports, e.g. `mbti.cognitiveFunctions.Ne` or `bigFive.facets.O1`. */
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

export type PersonalityMbtiLetter = 'E' | 'I' | 'S' | 'N' | 'T' | 'F' | 'J' | 'P';
export type PersonalityMbtiType =
  `${PersonalityMbtiLetter}${PersonalityMbtiLetter}${PersonalityMbtiLetter}${PersonalityMbtiLetter}`;

export interface UserPersonalityCognitiveFunctionAssessment {
  confidence: number;
  evidence: UserPersonalityEvidence[];
  function: PersonalityCognitiveFunction;
  /** Dominant/auxiliary/tertiary/inferior position in the function stack. */
  position: number;
  strength: number;
}

export type PersonalityStepIIFacet =
  | 'abstract-concrete'
  | 'accommodating-assertive'
  | 'act-imagine'
  | 'adhoc-systematic'
  | 'administrator-entrepreneur'
  | 'aggressive-peaceful'
  | 'change-excitement-seeking'
  | 'compassionate-logical'
  | 'compliant-dominant'
  | 'considerate-forceful'
  | 'controlling-informative'
  | 'enjoy-abstract'
  | 'enthusiastic-quiet'
  | 'exhausting-relaxed'
  | 'inclusive-logical'
  | 'judicial-intellectual'
  | 'leisurely-busy'
  | 'literary-technical'
  | 'orderly-unrestricted'
  | 'reflective-reactive';

export const PERSONALITY_STEP_II_FACETS: readonly PersonalityStepIIFacet[] = [
  'abstract-concrete',
  'accommodating-assertive',
  'act-imagine',
  'adhoc-systematic',
  'administrator-entrepreneur',
  'aggressive-peaceful',
  'change-excitement-seeking',
  'compassionate-logical',
  'compliant-dominant',
  'considerate-forceful',
  'controlling-informative',
  'enjoy-abstract',
  'enthusiastic-quiet',
  'exhausting-relaxed',
  'inclusive-logical',
  'judicial-intellectual',
  'leisurely-busy',
  'literary-technical',
  'orderly-unrestricted',
  'reflective-reactive',
];

export interface UserPersonalityStepIIFacetAssessment {
  confidence: number;
  evidence: UserPersonalityEvidence[];
  pole: PersonalityStepIIFacet;
  strength: number;
}

export interface UserPersonalityMbti {
  cognitiveFunctions: UserPersonalityCognitiveFunctionAssessment[];
  stepIIFacets: UserPersonalityStepIIFacetAssessment[];
  /** Four-letter MBTI type, one letter from each dichotomy (E/I, S/N, T/F, J/P). */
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

export const PERSONALITY_BIG_FIVE_FACETS: readonly PersonalityBigFiveFacet[] = [
  'O1',
  'O2',
  'O3',
  'O4',
  'O5',
  'O6',
  'C1',
  'C2',
  'C3',
  'C4',
  'C5',
  'C6',
  'E1',
  'E2',
  'E3',
  'E4',
  'E5',
  'E6',
  'A1',
  'A2',
  'A3',
  'A4',
  'A5',
  'A6',
  'N1',
  'N2',
  'N3',
  'N4',
  'N5',
  'N6',
];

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

export interface UserPersonalityBigFiveDomainScore {
  confidence: number;
  domain: PersonalityBigFiveDomain;
  /** Band derived from `score` at extraction time: low < 40 ≤ medium < 60 ≤ high. */
  level: PersonalityBigFiveDomainLevel;
  score: number;
}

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
  evidence: UserPersonalityEvidence[];
  mbti: UserPersonalityMbti;
}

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
