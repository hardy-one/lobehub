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
 * The contract is opt-out: absent or `true` both mean allowed, and only an explicit `false` turns
 * it off. That keeps existing accounts migration-free and leaves the server feature flags as the
 * real rollout gate — this switch can only narrow what the flags already allow.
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

    return memory?.personalityAnalysis !== false;
  } catch (error) {
    console.warn(
      '[personality] failed to read memory settings, treating personality analysis as allowed',
      { error, userId },
    );

    return true;
  }
};
