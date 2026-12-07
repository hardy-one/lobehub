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

export interface PersonalityProfileReader {
  getProfile: () => Promise<PersonalityProfileView | undefined>;
}

export interface LoadPersonalityInjectionOptions {
  /**
   * The run's memory gate — `globalMemoryEnabled` at the call site. It is required so no entry point
   * can load a profile without stating whether this run may read the user's memory at all: the
   * personality profile is part of that personal context, and a share visitor running without
   * `allowReadMemory` executes as the creator, so the share gate folds into the same flag.
   */
  memoryEnabled: boolean;
  /** Test seam; the production path reads through a user-scoped model. */
  reader?: PersonalityProfileReader;
  /**
   * Test seam for the user-facing opt-out; the production path reads the settings row with the
   * same database handle this load uses.
   */
  readUserMemorySettings?: UserMemorySettingsReader;
}

/**
 * Resolves the snapshot a run may inject, or `undefined` when the run may not read the user's
 * memory, the user switched personality analysis off, the profile is absent, or none of its thirty
 * facets carries evidence. Evidence lives only on the facet that quotes it, so the facet set is the
 * only content gate.
 *
 * The memory gate runs first and reads nothing at all, so a run that may not read memory neither
 * constructs the model nor touches the profile. The user's opt-out switch runs next, before the
 * profile read, so a switched-off account also performs no personality-profile database read.
 */
export const loadPersonalityInjectionSnapshot = async (
  db: LobeChatDatabase,
  userId: string,
  options: LoadPersonalityInjectionOptions,
): Promise<UserPersonalityInjectionSnapshot | undefined> => {
  if (!options.memoryEnabled) return undefined;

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
