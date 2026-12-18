'use client';

import { useCallback, useState } from 'react';

import { lambdaQuery } from '@/libs/trpc/client';

import type {
  PersonalityHistoryDetail,
  PersonalityHistoryItem,
  PersonalityProfileView,
} from './contract';

export type PersonalityLoadStatus = 'error' | 'loading' | 'ready';
export type PersonalityDetailStatus = 'error' | 'idle' | 'loading' | 'ready';

/** One history page: the timeline renders the newest revisions only. */
export const PERSONALITY_HISTORY_LIMIT = 20;

/**
 * Reads `personality.*` through the app's tRPC react-query client, the same
 * binding the other memory/settings pages use. `contract.ts` stays the UI-side
 * type source: the wire results are mapped onto it here.
 *
 * Queries keep their settled value when a background refetch fails, so a failed
 * refresh never blanks a profile that already rendered.
 */
export const usePersonality = () => {
  const utils = lambdaQuery.useUtils();
  const [activeHistoryId, setActiveHistoryId] = useState<string | null>(null);

  const profileQuery = lambdaQuery.personality.getProfile.useQuery(undefined, {
    // The page has its own error state with a retry action; react-query's default
    // three backoff retries would only delay it.
    retry: false,
  });
  const historyQuery = lambdaQuery.personality.listHistory.useQuery(
    { limit: PERSONALITY_HISTORY_LIMIT },
    { retry: false },
  );
  const detailQuery = lambdaQuery.personality.getHistoryDetail.useQuery(
    { id: activeHistoryId ?? '' },
    { enabled: Boolean(activeHistoryId), retry: false },
  );

  const rollbackMutation = lambdaQuery.personality.rollback.useMutation();

  const deleteMutation = lambdaQuery.personality.delete.useMutation();
  /** Open the detail drawer for one revision; the query is keyed by that id. */
  const openHistory = useCallback((id: string) => setActiveHistoryId(id), []);
  const closeHistory = useCallback(() => setActiveHistoryId(null), []);

  const retry = useCallback(async () => {
    await profileQuery.refetch();
  }, [profileQuery]);

  const retryHistory = useCallback(async () => {
    await historyQuery.refetch();
  }, [historyQuery]);

  const retryDetail = useCallback(async () => {
    if (!activeHistoryId) return;
    await detailQuery.refetch();
  }, [activeHistoryId, detailQuery]);

  /** Refetch both reads without clearing what is on screen. Throws so the page can toast. */
  const refresh = useCallback(async () => {
    const [profileResult, historyResult] = await Promise.all([
      profileQuery.refetch(),
      historyQuery.refetch(),
    ]);
    if (profileResult.error) throw profileResult.error;
    if (historyResult.error) throw historyResult.error;
  }, [historyQuery, profileQuery]);

  /**
   * Restore a version, then re-read profile and history: the server writes a new
   * version, so the version badge and the timeline must both move.
   */
  const rollback = useCallback(
    async (version: number) => {
      const result = await rollbackMutation.mutateAsync({ toVersion: version });
      await Promise.all([
        utils.personality.getProfile.invalidate(),
        utils.personality.listHistory.invalidate(),
      ]);
      return result.version;
    },
    [rollbackMutation, utils],
  );
  /**
   * Clear the profile and its history, then close any open detail drawer and
   * re-read both lists so the page settles into the empty state.
   */
  const deleteProfile = useCallback(async () => {
    await deleteMutation.mutateAsync();
    setActiveHistoryId(null);
    await Promise.all([
      utils.personality.getProfile.invalidate(),
      utils.personality.listHistory.invalidate(),
    ]);
  }, [deleteMutation, utils]);

  const profile: PersonalityProfileView | null = profileQuery.data?.profile ?? null;
  const history: PersonalityHistoryItem[] = historyQuery.data?.items ?? [];
  const detail: PersonalityHistoryDetail | null = detailQuery.data?.item ?? null;

  // `undefined` data means "no successful result yet": a settled empty answer is
  // `{ profile: null }`, which must not be mistaken for loading or failure.
  const status: PersonalityLoadStatus = profileQuery.data
    ? 'ready'
    : profileQuery.error
      ? 'error'
      : 'loading';
  const historyStatus: PersonalityLoadStatus = historyQuery.data
    ? 'ready'
    : historyQuery.error
      ? 'error'
      : 'loading';
  const detailStatus: PersonalityDetailStatus = !activeHistoryId
    ? 'idle'
    : detailQuery.data
      ? 'ready'
      : detailQuery.error
        ? 'error'
        : 'loading';

  return {
    activeHistoryId,
    closeHistory,
    deleteProfile,
    detail,
    detailStatus,
    error: profileQuery.error,
    history,
    historyStatus,
    isDeleting: deleteMutation.isPending,
    isRefreshing: profileQuery.isFetching || historyQuery.isFetching,
    isRollingBack: rollbackMutation.isPending,
    openHistory,
    profile,
    refresh,
    retry,
    retryDetail,
    retryHistory,
    rollback,
    status,
  };
};
