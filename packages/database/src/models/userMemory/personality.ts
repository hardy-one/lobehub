import { normalizePersonalityDocument } from '@lobechat/types';
import { and, desc, eq, inArray, sql } from 'drizzle-orm';

import { userPersonalityProfileHistories, userPersonalityProfiles } from '../../schemas';
import type { LobeChatDatabase, Transaction } from '../../type';

export class UserPersonalityProfileNotFoundError extends Error {
  constructor() {
    super('User personality profile was not found');
    this.name = 'UserPersonalityProfileNotFoundError';
  }
}

export class UserPersonalityVersionNotFoundError extends Error {
  constructor(toVersion: number) {
    super(`User personality version ${toVersion} was not found`);
    this.name = 'UserPersonalityVersionNotFoundError';
  }
}

export class UserPersonalityInvalidCursorError extends Error {
  constructor() {
    super('User personality history cursor is invalid');
    this.name = 'UserPersonalityInvalidCursorError';
  }
}

export type UserPersonalityProfileRow = typeof userPersonalityProfiles.$inferSelect;
export type UserPersonalityProfileHistoryRow = typeof userPersonalityProfileHistories.$inferSelect;

export interface PersonalityHistoryItem {
  createdAt: Date;
  /** Only the MBTI type is projected from the snapshot for list rows. */
  document?: { mbti?: { type?: string } };
  editedBy: string | null;
  id: string;
  nextVersion: number | null;
  previousVersion: number | null;
  sourceIds: string[];
}

export interface PersonalityHistoryPage {
  items: PersonalityHistoryItem[];
  nextCursor?: string;
}

export interface PersonalityHistoryDetail {
  createdAt: Date;
  diff: UserPersonalityProfileHistoryRow['diff'];
  document: UserPersonalityProfileHistoryRow['document'];
  editedBy: string | null;
  id: string;
  memoryIds: string[];
  metadata: UserPersonalityProfileHistoryRow['metadata'];
  nextVersion: number | null;
  previousVersion: number | null;
  reasoning: string | null;
  sourceIds: string[];
}

export interface PersonalityProfileView {
  capturedAt: Date;
  document: UserPersonalityProfileRow['document'];
  metadata: UserPersonalityProfileRow['metadata'];
  state: string | null;
  updatedAt: Date;
  userId: string | null;
  version: number;
}

export interface RollbackPersonalityResult {
  version: number;
}

/**
 * Personality history retention policy — the single place to tune it.
 * `pruneHistories()` deletes a version only when all of these hold: it is
 * older than `HISTORY_RETENTION_DAYS`, it is not among the newest
 * `HISTORY_MIN_KEEP` versions for the user, its `metadata.typeSwitch` is
 * empty, and it is neither a rollback row nor a rollback target. Each run
 * deletes at most `HISTORY_PRUNE_BATCH_LIMIT` rows for one user.
 * The hourly workflow calls it only after a persisted round whose version
 * is a multiple of `HISTORY_PRUNE_EVERY_N_VERSIONS`, so pruning does not
 * scan every user every hour.
 */
export const HISTORY_RETENTION_DAYS = 7;
export const HISTORY_MIN_KEEP = 20;
export const HISTORY_PRUNE_BATCH_LIMIT = 100;
export const HISTORY_PRUNE_EVERY_N_VERSIONS = 24;

export interface PrunePersonalityHistoriesOptions {
  batchLimit?: number;
  minKeep?: number;
  now?: Date;
  retentionDays?: number;
}

export interface PrunePersonalityHistoriesResult {
  deleted: number;
}

const DEFAULT_HISTORY_LIMIT = 20;
const HISTORY_CURSOR_PREFIX = 'offset:';

const encodeHistoryCursor = (offset: number): string =>
  Buffer.from(`${HISTORY_CURSOR_PREFIX}${offset}`).toString('base64url');

const decodeHistoryCursor = (cursor: string): number => {
  const decoded = Buffer.from(cursor, 'base64url').toString();
  if (!decoded.startsWith(HISTORY_CURSOR_PREFIX)) {
    throw new UserPersonalityInvalidCursorError();
  }

  const offset = decoded.slice(HISTORY_CURSOR_PREFIX.length);
  if (!/^\d+$/.test(offset)) throw new UserPersonalityInvalidCursorError();

  return Number(offset);
};

const hasTypeSwitchAnchor = (metadata: UserPersonalityProfileHistoryRow['metadata']): boolean =>
  !!metadata &&
  typeof metadata === 'object' &&
  !Array.isArray(metadata) &&
  metadata.typeSwitch != null;

const ROLLBACK_TARGET_VERSION_PATTERN = /^Rollback to version (\d+)$/;

/**
 * Personal-scope reader/writer for the personality profile tables. The owner is
 * fixed by the constructor: no method takes a user id, so a caller cannot read
 * or roll back another user's profile.
 */
export class UserPersonalityModel {
  private readonly db: LobeChatDatabase;
  private readonly userId: string;

  constructor(db: LobeChatDatabase, userId: string) {
    this.db = db;
    this.userId = userId;
  }

  getProfile = async (): Promise<PersonalityProfileView | undefined> => {
    const [profile] = await this.db
      .select({
        capturedAt: userPersonalityProfiles.capturedAt,
        document: userPersonalityProfiles.document,
        metadata: userPersonalityProfiles.metadata,
        state: userPersonalityProfiles.state,
        updatedAt: userPersonalityProfiles.updatedAt,
        userId: userPersonalityProfiles.userId,
        version: userPersonalityProfiles.version,
      })
      .from(userPersonalityProfiles)
      .where(eq(userPersonalityProfiles.userId, this.userId))
      .limit(1);

    return profile
      ? { ...profile, document: normalizePersonalityDocument(profile.document) }
      : profile;
  };

  listHistory = async (params: {
    cursor?: string | null;
    limit?: number;
  }): Promise<PersonalityHistoryPage> => {
    const limit = params.limit ?? DEFAULT_HISTORY_LIMIT;
    const offset = params.cursor ? decodeHistoryCursor(params.cursor) : 0;

    const rows = await this.db
      .select({
        createdAt: userPersonalityProfileHistories.createdAt,
        mbtiType: sql<
          string | null
        >`${userPersonalityProfileHistories.document}->'mbti'->>'type'`.as('mbtiType'),
        editedBy: userPersonalityProfileHistories.editedBy,
        id: userPersonalityProfileHistories.id,
        nextVersion: userPersonalityProfileHistories.nextVersion,
        previousVersion: userPersonalityProfileHistories.previousVersion,
        sourceIds: userPersonalityProfileHistories.sourceIds,
      })
      .from(userPersonalityProfileHistories)
      .where(eq(userPersonalityProfileHistories.userId, this.userId))
      .orderBy(
        desc(userPersonalityProfileHistories.createdAt),
        desc(userPersonalityProfileHistories.id),
      )
      .limit(limit + 1)
      .offset(offset);

    const hasMore = rows.length > limit;
    const items = rows.slice(0, limit).map((row) => ({
      createdAt: row.createdAt,
      document: row.mbtiType ? { mbti: { type: row.mbtiType } } : undefined,
      editedBy: row.editedBy,
      id: row.id,
      nextVersion: row.nextVersion,
      previousVersion: row.previousVersion,
      sourceIds: row.sourceIds ?? [],
    }));

    return hasMore ? { items, nextCursor: encodeHistoryCursor(offset + limit) } : { items };
  };

  getHistoryDetail = async (id: string): Promise<PersonalityHistoryDetail | undefined> => {
    const [row] = await this.db
      .select({
        createdAt: userPersonalityProfileHistories.createdAt,
        diff: userPersonalityProfileHistories.diff,
        document: userPersonalityProfileHistories.document,
        editedBy: userPersonalityProfileHistories.editedBy,
        id: userPersonalityProfileHistories.id,
        memoryIds: userPersonalityProfileHistories.memoryIds,
        metadata: userPersonalityProfileHistories.metadata,
        nextVersion: userPersonalityProfileHistories.nextVersion,
        previousVersion: userPersonalityProfileHistories.previousVersion,
        reasoning: userPersonalityProfileHistories.reasoning,
        sourceIds: userPersonalityProfileHistories.sourceIds,
      })
      .from(userPersonalityProfileHistories)
      .where(
        and(
          eq(userPersonalityProfileHistories.id, id),
          eq(userPersonalityProfileHistories.userId, this.userId),
        ),
      )
      .limit(1);

    if (!row) return undefined;

    return {
      ...row,
      document: normalizePersonalityDocument(row.document),
      memoryIds: row.memoryIds ?? [],
      sourceIds: row.sourceIds ?? [],
    };
  };

  /**
   * Purge the caller's personality profile and every revision in one transaction.
   * Histories go first so the `profileId` foreign key never points at a missing
   * profile; any failure rolls the whole purge back.
   */
  delete = async (): Promise<void> => {
    await this.db.transaction(async (tx) => {
      await tx
        .delete(userPersonalityProfileHistories)
        .where(eq(userPersonalityProfileHistories.userId, this.userId));
      await tx
        .delete(userPersonalityProfiles)
        .where(eq(userPersonalityProfiles.userId, this.userId));
    });
  };

  /**
   * Delete this user's history rows that fall outside the retention policy
   * (see `HISTORY_RETENTION_DAYS` / `HISTORY_MIN_KEEP` above): older than the
   * retention window, beyond the newest `minKeep` versions, no
   * `metadata.typeSwitch` anchor, and neither a rollback row nor the target
   * version a rollback row points at. Scoped to this user, capped at
   * `batchLimit` rows per run, and idempotent — rows already gone are simply
   * never selected again. The profile row is never touched.
   */
  pruneHistories = async (
    params: PrunePersonalityHistoriesOptions = {},
  ): Promise<PrunePersonalityHistoriesResult> => {
    const now = params.now ?? new Date();
    const retentionDays = params.retentionDays ?? HISTORY_RETENTION_DAYS;
    const minKeep = Math.max(0, Math.floor(params.minKeep ?? HISTORY_MIN_KEEP));
    const batchLimit = Math.max(0, Math.floor(params.batchLimit ?? HISTORY_PRUNE_BATCH_LIMIT));
    if (batchLimit === 0) return { deleted: 0 };

    const cutoff = new Date(now.getTime() - retentionDays * 24 * 60 * 60 * 1000);

    // Light projection on purpose: the full `document`/`diff` snapshots are
    // the large columns and never needed to decide retention.
    const rows = await this.db
      .select({
        createdAt: userPersonalityProfileHistories.createdAt,
        editedBy: userPersonalityProfileHistories.editedBy,
        id: userPersonalityProfileHistories.id,
        metadata: userPersonalityProfileHistories.metadata,
        nextVersion: userPersonalityProfileHistories.nextVersion,
        reasoning: userPersonalityProfileHistories.reasoning,
      })
      .from(userPersonalityProfileHistories)
      .where(eq(userPersonalityProfileHistories.userId, this.userId))
      .orderBy(
        desc(userPersonalityProfileHistories.createdAt),
        desc(userPersonalityProfileHistories.id),
      );

    const rollbackTargetVersions = new Set<number>();
    for (const row of rows) {
      if (row.editedBy !== 'rollback') continue;
      const target = row.reasoning?.match(ROLLBACK_TARGET_VERSION_PATTERN);
      if (target) rollbackTargetVersions.add(Number(target[1]));
    }

    const candidateIds: string[] = [];
    for (const [index, row] of rows.entries()) {
      if (candidateIds.length >= batchLimit) break;

      const isWithinMinKeep = index < minKeep;
      const isOlderThanRetention = new Date(row.createdAt).getTime() < cutoff.getTime();
      const isTypeSwitchAnchor = hasTypeSwitchAnchor(row.metadata);
      const isRollbackRow = row.editedBy === 'rollback';
      const isRollbackTarget =
        row.nextVersion != null && rollbackTargetVersions.has(row.nextVersion);

      if (
        !isWithinMinKeep &&
        isOlderThanRetention &&
        !isTypeSwitchAnchor &&
        !isRollbackRow &&
        !isRollbackTarget
      ) {
        candidateIds.push(row.id);
      }
    }

    if (candidateIds.length === 0) return { deleted: 0 };

    const deletedRows = await this.db
      .delete(userPersonalityProfileHistories)
      .where(
        and(
          eq(userPersonalityProfileHistories.userId, this.userId),
          inArray(userPersonalityProfileHistories.id, candidateIds),
        ),
      )
      .returning({ id: userPersonalityProfileHistories.id });

    return { deleted: deletedRows.length };
  };

  /**
   * Restore `toVersion`'s snapshot as a *new* version. The profile row and the
   * new history row are written in one transaction; no history row is deleted,
   * so the rollback itself stays auditable.
   */
  rollback = async (toVersion: number): Promise<RollbackPersonalityResult> => {
    return this.db.transaction(async (tx) => this.rollbackInTransaction(tx, toVersion));
  };

  private rollbackInTransaction = async (
    tx: Transaction,
    toVersion: number,
  ): Promise<RollbackPersonalityResult> => {
    const [profile] = await tx
      .select()
      .from(userPersonalityProfiles)
      .where(eq(userPersonalityProfiles.userId, this.userId))
      .limit(1)
      .for('update');

    if (!profile) throw new UserPersonalityProfileNotFoundError();

    const [target] = await tx
      .select()
      .from(userPersonalityProfileHistories)
      .where(
        and(
          eq(userPersonalityProfileHistories.userId, this.userId),
          eq(userPersonalityProfileHistories.profileId, profile.id),
          eq(userPersonalityProfileHistories.nextVersion, toVersion),
        ),
      )
      .orderBy(
        desc(userPersonalityProfileHistories.createdAt),
        desc(userPersonalityProfileHistories.id),
      )
      .limit(1);

    if (!target) throw new UserPersonalityVersionNotFoundError(toVersion);

    const nextVersion = profile.version + 1;

    // Restore the snapshot's metadata alongside its document: the evidence ledger, material cursor
    // and pending state belong to the version being restored, and keeping the current ones would
    // leave the document and the ledger describing different evidence.
    await tx
      .update(userPersonalityProfiles)
      .set({
        document: target.document,
        metadata: target.metadata,
        updatedAt: new Date(),
        version: nextVersion,
      })
      .where(eq(userPersonalityProfiles.id, profile.id));

    await tx.insert(userPersonalityProfileHistories).values({
      document: target.document,
      editedBy: 'rollback',
      memoryIds: target.memoryIds,
      metadata: target.metadata,
      nextVersion,
      previousVersion: profile.version,
      profileId: profile.id,
      reasoning: `Rollback to version ${toVersion}`,
      sourceIds: target.sourceIds,
      userId: this.userId,
    });

    return { version: nextVersion };
  };
}
