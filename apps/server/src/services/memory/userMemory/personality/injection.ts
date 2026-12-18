import type { UserPersonalityInjectionSnapshot } from '@lobechat/context-engine';
import { hasLedgerEvidence, hasPersonalityEvidence } from '@lobechat/context-engine';
import {
  deriveFacetObservations,
  readPersonalityEvidenceLedger,
} from '@lobechat/memory-user-memory';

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
 * memory, the user switched personality analysis off, the profile is absent, or the profile holds
 * neither facet evidence nor a usable evidence ledger.
 *
 * A ledger-based row carries no facet evidence at all: its Big Five half is derived here, from the
 * judgements, into the four bands and the coverage word the injector renders. A row written before
 * the ledger existed falls back to its stored conclusion and MBTI block and renders no Big Five
 * readings — never the retired 0–100 scores.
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
  if (!profile) return undefined;

  const ledger = readPersonalityEvidenceLedger(profile.metadata?.evidenceLedger);
  const observations = ledger ? deriveFacetObservations(ledger) : undefined;
  if (!hasPersonalityEvidence(profile.document) && !hasLedgerEvidence(observations)) {
    return undefined;
  }

  return {
    capturedAt: profile.capturedAt,
    document: profile.document,
    ...(ledger ? { indicatorSetVersion: ledger.indicatorSetVersion } : {}),
    ...(observations ? { observations } : {}),
    userId: profile.userId ?? userId,
    version: profile.version,
  };
};
