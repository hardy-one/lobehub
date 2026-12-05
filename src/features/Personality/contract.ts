import type { UserPersonalityDocument, UserPersonalityProfileDiff } from '@lobechat/types';

/**
 * Wire shapes of the `personality.*` TRPC procedures (LOBE-430).
 *
 * The UI is built against this fixed contract while the server procedures are
 * developed in parallel; `mock/` implements the same interface with demo data.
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
  state: string | null;
  updatedAt: Date;
  userId: string | null;
  version: number;
}

export interface PersonalityProfileResponse {
  profile: PersonalityProfileView | null;
}

export interface PersonalityHistoryItem {
  createdAt: Date;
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

export interface PersonalityService {
  getHistoryDetail: (input: { id: string }) => Promise<PersonalityHistoryDetailResponse>;
  getProfile: () => Promise<PersonalityProfileResponse>;
  listHistory: (input?: { cursor?: string; limit?: number }) => Promise<PersonalityHistoryResponse>;
  /** `toVersion` restores that version's snapshot as a new version. */
  rollback: (input: { toVersion: number }) => Promise<PersonalityRollbackResponse>;
}
