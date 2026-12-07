import type { UserPersonalityInjectionSnapshot } from '@lobechat/context-engine';
import { hasPersonalityEvidence } from '@lobechat/context-engine';

import {
  type PersonalityProfileView,
  UserPersonalityModel,
} from '@/database/models/userMemory/personality';
import type { LobeChatDatabase } from '@/database/type';

import {
  createUserMemorySettingsReader,
  isPersonalityAnalysisEnabled,
  type UserMemorySettingsReader,
} from './switch';

/**
 * Independent rollout gate for injecting the persisted personality profile. It is deliberately
 * separate from `MEMORY_USER_MEMORY_FEATURE_FLAG_PERSONALITY_EXTRACTION`: extraction can keep
 * running while injection stays off.
 */
export const PERSONALITY_INJECTION_FEATURE_FLAG =
  'MEMORY_USER_MEMORY_FEATURE_FLAG_PERSONALITY_INJECTION';

export const isPersonalityInjectionEnabled = (env: NodeJS.ProcessEnv = process.env): boolean =>
  env[PERSONALITY_INJECTION_FEATURE_FLAG] === 'true';

export interface PersonalityProfileReader {
  getProfile: () => Promise<PersonalityProfileView | undefined>;
}

export interface LoadPersonalityInjectionOptions {
  /** Test/rollout override. Defaults to the environment flag. */
  enabled?: boolean;
  /** Test seam; the production path reads through a user-scoped model. */
  reader?: PersonalityProfileReader;
  /**
   * Test seam for the user-facing opt-out; the production path reads the settings row with the
   * same database handle this load uses.
   */
  readUserMemorySettings?: UserMemorySettingsReader;
}

/**
 * Resolves the snapshot a run may inject, or `undefined` when injection is off, the user switched
 * personality analysis off, the profile is absent, or none of its thirty facets carries evidence.
 * Evidence lives only on the facet that quotes it, so the facet set is the only content gate.
 *
 * The two gates run in a fixed order — feature flag, then the user's opt-out switch, and only then
 * the profile read — so an off run (by flag or by setting) performs no personality-profile
 * database read at all.
 */
export const loadPersonalityInjectionSnapshot = async (
  db: LobeChatDatabase,
  userId: string,
  options: LoadPersonalityInjectionOptions = {},
): Promise<UserPersonalityInjectionSnapshot | undefined> => {
  const enabled = options.enabled ?? isPersonalityInjectionEnabled();
  if (!enabled) return undefined;

  const readSettings = options.readUserMemorySettings ?? createUserMemorySettingsReader(db);
  if (!(await isPersonalityAnalysisEnabled(userId, readSettings))) return undefined;

  const reader = options.reader ?? new UserPersonalityModel(db, userId);
  const profile = await reader.getProfile();
  if (!profile || !hasPersonalityEvidence(profile.document)) return undefined;

  return {
    capturedAt: profile.capturedAt,
    document: profile.document,
    userId: profile.userId ?? userId,
    version: profile.version,
  };
};
