import type {
  PersonalityFacetObservation,
  UserPersonalityDocument,
  UserPersonalityProfileDiff,
} from '@lobechat/types';

/**
 * Wire shapes of the `personality.*` TRPC procedures (LOBE-430).
 *
 * These are the UI-side types the page and its components are written against;
 * `usePersonality` maps the tRPC results onto them.
 * Do not extend it from the UI side — the server owns the contract.
 * Server side: `apps/server/src/routers/lambda/personality.ts` and
 * `packages/database/src/models/userMemory/personality.ts`.
 */

/**
 * What `personality.getProfile` actually selects. It is the row view derived from
 * the profile columns, so there is no `id` / `createdAt` / `capturedAt` on the
 * wire: use `updatedAt` and `version` to describe the row's age.
 */
export interface PersonalityProfileView {
  document: UserPersonalityDocument;
  metadata: Record<string, unknown> | null;
  metadataState: PersonalityMetadataState;
  /**
   * Big Five readings derived on the server from `metadata.evidenceLedger`. Absent on a row written
   * before the ledger existed: that absence is what the page turns into the "no data yet" state, and
   * it is never filled in from the retired 0–100 scores still stored in the document.
   */
  observations?: PersonalityFacetObservation[];
  state: string | null;
  updatedAt: Date;
  userId: string | null;
  version: number;
}

export interface PersonalityMetadataState {
  /** Dimensions waiting for a second consistent round, keyed by dimension id. */
  pending: Record<string, { lean: string; rounds: number }>;
  /** The most recent letter change, or null when no letter moved. */
  typeSwitch: {
    applied: boolean;
    dimension: string;
    from: string;
    reason: string;
    to: string;
  } | null;
}

export interface PersonalityProfileResponse {
  profile: PersonalityProfileView | null;
}

export interface PersonalityHistoryItem {
  createdAt: Date;
  /**
   * List rows only carry the MBTI type from the snapshot, so the timeline can
   * show it without fetching the full document. Older rows may omit it.
   */
  document?: { mbti?: { type?: string } };
  editedBy: string | null;
  id: string;
  nextVersion: number | null;
  previousVersion: number | null;
  /** Always an array on the wire; the server normalizes a null column to `[]`. */
  sourceIds: string[];
}

export interface PersonalityHistoryDetail extends PersonalityHistoryItem {
  diff: UserPersonalityProfileDiff[] | null;
  document: UserPersonalityDocument;
  /** Memories behind this revision; always an array on the wire. */
  memoryIds: string[];
  metadata: Record<string, unknown> | null;
  metadataState: PersonalityMetadataState;
  reasoning: string | null;
}

export interface PersonalityHistoryResponse {
  items: PersonalityHistoryItem[];
  nextCursor?: string;
}

/**
 * `personality.getHistoryDetail` throws NOT_FOUND instead of returning an empty
 * payload, so a successful response always carries the detail.
 */
export interface PersonalityHistoryDetailResponse {
  item: PersonalityHistoryDetail;
}

export interface PersonalityRollbackResponse {
  version: number;
}
