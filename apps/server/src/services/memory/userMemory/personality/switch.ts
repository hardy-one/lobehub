import type { UserMemorySettings } from '@lobechat/types';

import { UserModel } from '@/database/models/user';
import type { LobeChatDatabase } from '@/database/type';

/** Reads the `memory` slice of a user's settings. Injectable so a unit test needs no database. */
export type UserMemorySettingsReader = (userId: string) => Promise<UserMemorySettings | undefined>;

/** The production reader: one primary-key lookup on `user_settings`, no cache layer. */
export const createUserMemorySettingsReader =
  (db: LobeChatDatabase): UserMemorySettingsReader =>
  async (userId) => {
    const settings = await new UserModel(db, userId).getUserSettings();

    return settings?.memory as UserMemorySettings | undefined;
  };
/**
 * The user-facing opt-out switch for personality (MBTI + Big Five) analysis.
 *
 * Two settings decide it, and the parent wins:
 *
 * - `memory.enabled === false` means the user switched user memory off entirely, so the analysis is
 *   off server-side no matter what the sub-switch holds. The sub-switch renders as off in that case
 *   and its stored value is deliberately left alone, so it cannot be consulted on its own: before
 *   this check a parent-off account kept running analysis because the sub-switch still read `true`.
 * - `memory.personalityAnalysis` is the opt-out contract: absent or `true` both mean allowed, and
 *   only an explicit `false` turns it off. That keeps existing accounts migration-free, and because
 *   this switch is the only gate, an account that never touches it keeps the analysis it has today.
 *
 * A failed read cannot prove the user opted in, and this gate decides both extraction and prompt
 * injection, so it fails closed: the round is skipped and retried on the next schedule, and the next
 * round reads the setting again instead of trusting a decision it could not make.
 */
export const isPersonalityAnalysisEnabled = async (
  userId: string,
  readSettings: UserMemorySettingsReader,
): Promise<boolean> => {
  try {
    const memory = await readSettings(userId);

    // The parent switch: memory off means analysis off, whatever the sub-switch stores.
    if (memory?.enabled === false) return false;

    return memory?.personalityAnalysis !== false;
  } catch (error) {
    console.warn(
      '[personality] failed to read memory settings, treating personality analysis as disabled',
      { error, userId },
    );

    return false;
  }
};

/** Resolves the opt-out switch for one user. Injectable so a workflow can reuse one decision. */
export type PersonalityAnalysisGate = (userId: string) => Promise<boolean>;

/**
 * Memoizes the opt-out gate for one run segment, such as one user's extraction step.
 *
 * A step asks the switch more than once for the same user (the workflow before collecting material,
 * the extraction service before reading a profile), and every distinct user is read once. The memo
 * lives only in this closure, so the next run (or the next user's step) creates a new gate and
 * re-reads `user_settings`: a user who changes the switch is honored by the next round instead of a
 * stale process-wide cache.
 */
export const createRunPersonalityAnalysisGate = (
  readSettings: UserMemorySettingsReader,
): PersonalityAnalysisGate => {
  const decisions = new Map<string, Promise<boolean>>();

  return (userId) => {
    let decision = decisions.get(userId);
    if (!decision) {
      decision = isPersonalityAnalysisEnabled(userId, readSettings);
      decisions.set(userId, decision);
    }

    return decision;
  };
};
