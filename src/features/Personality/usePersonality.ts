'use client';

import { useCallback, useEffect, useRef, useState } from 'react';

import type {
  PersonalityHistoryDetailResponse,
  PersonalityHistoryItem,
  PersonalityProfileView,
} from './contract';
import { personalityMockService } from './mock';

export type PersonalityLoadStatus = 'error' | 'loading' | 'ready';

/**
 * Owns the page's data lifecycle: one profile read, one history read, then
 * explicit refresh / rollback. Both reads settle independently so a failed
 * history does not blank a profile that already arrived.
 */
export const usePersonality = () => {
  const [profile, setProfile] = useState<PersonalityProfileView | null>(null);
  const [history, setHistory] = useState<PersonalityHistoryItem[]>([]);
  const [status, setStatus] = useState<PersonalityLoadStatus>('loading');
  const [historyStatus, setHistoryStatus] = useState<PersonalityLoadStatus>('loading');
  const [error, setError] = useState<unknown>(null);
  const [isRefreshing, setIsRefreshing] = useState(false);
  const [isRollingBack, setIsRollingBack] = useState(false);
  const requestId = useRef(0);

  const loadHistory = useCallback(async (request: number) => {
    setHistoryStatus('loading');
    try {
      const result = await personalityMockService.listHistory();
      if (requestId.current !== request) return;
      setHistory(result.items);
      setHistoryStatus('ready');
    } catch {
      if (requestId.current !== request) return;
      setHistoryStatus('error');
    }
  }, []);

  const load = useCallback(async () => {
    const request = ++requestId.current;
    setStatus('loading');
    setError(null);
    setHistoryStatus('loading');

    try {
      const result = await personalityMockService.getProfile();
      if (requestId.current !== request) return;
      setProfile(result.profile);
      setStatus('ready');
    } catch (loadError) {
      if (requestId.current !== request) return;
      setError(loadError);
      setStatus('error');
      return;
    }

    await loadHistory(request);
  }, [loadHistory]);

  useEffect(() => {
    void load();
  }, [load]);

  const retryHistory = useCallback(() => {
    void loadHistory(++requestId.current);
  }, [loadHistory]);

  /** Refetch both reads without clearing what is on screen. Throws so the page can toast. */
  const refresh = useCallback(async () => {
    setIsRefreshing(true);
    try {
      const [profileResult, historyResult] = await Promise.all([
        personalityMockService.getProfile(),
        personalityMockService.listHistory(),
      ]);
      setProfile(profileResult.profile);
      setHistory(historyResult.items);
      setStatus('ready');
      setHistoryStatus('ready');
      setError(null);
    } finally {
      setIsRefreshing(false);
    }
  }, []);

  const rollback = useCallback(async (version: number) => {
    setIsRollingBack(true);
    try {
      const result = await personalityMockService.rollback({ toVersion: version });
      const [profileResult, historyResult] = await Promise.all([
        personalityMockService.getProfile(),
        personalityMockService.listHistory(),
      ]);
      setProfile(profileResult.profile);
      setHistory(historyResult.items);
      return result.version;
    } finally {
      setIsRollingBack(false);
    }
  }, []);

  const getHistoryDetail = useCallback(
    (id: string): Promise<PersonalityHistoryDetailResponse> =>
      personalityMockService.getHistoryDetail({ id }),
    [],
  );

  return {
    error,
    getHistoryDetail,
    history,
    historyStatus,
    isRefreshing,
    isRollingBack,
    profile,
    refresh,
    retry: load,
    retryHistory,
    rollback,
    status,
  };
};
