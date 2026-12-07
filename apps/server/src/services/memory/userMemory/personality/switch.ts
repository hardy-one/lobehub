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
 * A failed read must not pause analysis for everyone, so it is treated as allowed and logged:
 * otherwise one database hiccup would read as a global opt-out.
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
      '[personality] failed to read memory settings, treating personality analysis as allowed',
      { error, userId },
    );

    return true;
  }
};
