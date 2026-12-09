import { act, renderHook, waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { usePersonality } from './usePersonality';

const hooks = vi.hoisted(() => ({
  deleteMutateAsync: vi.fn(),
  invalidate: vi.fn(),
  getProfileRefetch: vi.fn(),
  listHistoryRefetch: vi.fn(),
  getHistoryDetailRefetch: vi.fn(),
}));

vi.mock('@/libs/trpc/client', () => ({
  lambdaQuery: {
    useUtils: () => ({
      personality: {
        getHistoryDetail: { invalidate: hooks.invalidate },
        getProfile: { invalidate: hooks.invalidate },
        listHistory: { invalidate: hooks.invalidate },
      },
    }),
    personality: {
      delete: {
        useMutation: () => ({ isPending: false, mutateAsync: hooks.deleteMutateAsync }),
      },
      getHistoryDetail: {
        useQuery: () => ({ data: undefined, error: null, refetch: hooks.getHistoryDetailRefetch }),
      },
      getProfile: {
        useQuery: () => ({
          data: { profile: null },
          error: null,
          refetch: hooks.getProfileRefetch,
        }),
      },
      listHistory: {
        useQuery: () => ({ data: { items: [] }, error: null, refetch: hooks.listHistoryRefetch }),
      },
      rollback: { useMutation: () => ({ isPending: false, mutateAsync: vi.fn() }) },
    },
  },
}));

describe('usePersonality.deleteProfile', () => {
  it('calls personality.delete then invalidates profile and history queries', async () => {
    hooks.deleteMutateAsync.mockResolvedValue({ success: true });
    hooks.invalidate.mockResolvedValue(undefined);

    const { result } = renderHook(() => usePersonality());

    await act(async () => {
      await result.current.deleteProfile();
    });

    expect(hooks.deleteMutateAsync).toHaveBeenCalledOnce();
    await waitFor(() => expect(hooks.invalidate).toHaveBeenCalledTimes(2));
  });

  it('does not invalidate as if successful when the mutation rejects', async () => {
    hooks.deleteMutateAsync.mockRejectedValue(new Error('delete failed'));
    hooks.invalidate.mockClear();

    const { result } = renderHook(() => usePersonality());

    await expect(
      act(async () => {
        await result.current.deleteProfile();
      }),
    ).rejects.toThrow('delete failed');
    expect(hooks.invalidate).not.toHaveBeenCalled();
  });
});
