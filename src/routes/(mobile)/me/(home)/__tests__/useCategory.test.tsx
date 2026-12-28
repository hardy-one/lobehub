import { act, renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import * as activeWorkspaceSlugModule from '@/business/client/hooks/useActiveWorkspaceSlug';
import type * as ConstVersionModule from '@/const/version';
import { ServerConfigStoreProvider } from '@/store/serverConfig/Provider';
import { useUserStore } from '@/store/user';

import { useCategory } from '../features/useCategory';

const wrapper: React.JSXElementConstructor<{ children: React.ReactNode }> = ({ children }) => (
  <ServerConfigStoreProvider>{children}</ServerConfigStoreProvider>
);

// Mock dependencies
const mockNavigate = vi.fn();
vi.mock('react-router', () => ({
  useNavigate: () => mockNavigate,
}));

vi.mock('react-i18next', () => ({
  useTranslation: vi.fn(() => ({
    t: vi.fn((key) => key),
  })),
}));

// Mock version constants
vi.mock('@/const/version', async (importOriginal) => {
  const actual = await importOriginal<typeof ConstVersionModule>();
  return {
    ...actual,
    isServerMode: false,
  };
});

afterEach(() => {
  mockNavigate.mockReset();
  vi.restoreAllMocks();
});

describe('useCategory', () => {
  it('should return correct items when the user is logged in with authentication', () => {
    act(() => {
      useUserStore.setState({ isSignedIn: true });
    });

    const { result } = renderHook(() => useCategory(), { wrapper });

    act(() => {
      const items = result.current;
      expect(items.some((item) => item.key === 'profile')).toBe(true);
      expect(items.some((item) => item.key === 'setting')).toBe(true);
      expect(items.some((item) => item.key === 'docs')).toBe(true);
      expect(items.some((item) => item.key === 'feedback')).toBe(true);
      expect(items.some((item) => item.key === 'agents')).toBe(true);
      expect(items.some((item) => item.key === 'tasks')).toBe(true);
      expect(items.some((item) => item.key === 'marketplace')).toBe(true);
      expect(items.some((item) => item.key === 'changelog')).toBe(true);
    });
  });

  it('should return correct items when the user is not logged in', () => {
    act(() => {
      useUserStore.setState({ isSignedIn: false });
    });

    const { result } = renderHook(() => useCategory(), { wrapper });

    act(() => {
      const items = result.current;
      expect(items.some((item) => item.key === 'profile')).toBe(false);
      expect(items.some((item) => item.key === 'setting')).toBe(false);
      expect(items.some((item) => item.key === 'data')).toBe(false);
      expect(items.some((item) => item.key === 'docs')).toBe(true);
      expect(items.some((item) => item.key === 'feedback')).toBe(true);
      expect(items.some((item) => item.key === 'changelog')).toBe(true);
    });
  });

  it('prefixes the secondary navigation entries with the active workspace slug', () => {
    vi.spyOn(activeWorkspaceSlugModule, 'getActiveWorkspaceSlug').mockReturnValue('acme');
    act(() => {
      useUserStore.setState({ isSignedIn: true });
    });

    const { result } = renderHook(() => useCategory(), { wrapper });
    const getItem = (key: string) => result.current.find((item) => item.key === key);

    getItem('agents')?.onClick?.();
    expect(mockNavigate).toHaveBeenLastCalledWith('/acme/agents');

    getItem('tasks')?.onClick?.();
    expect(mockNavigate).toHaveBeenLastCalledWith('/acme/tasks');

    getItem('marketplace')?.onClick?.();
    expect(mockNavigate).toHaveBeenLastCalledWith('/acme/marketplace');
  });

  it('keeps personal entries unprefixed while a workspace is active', () => {
    vi.spyOn(activeWorkspaceSlugModule, 'getActiveWorkspaceSlug').mockReturnValue('acme');
    act(() => {
      useUserStore.setState({ isSignedIn: true });
    });

    const { result } = renderHook(() => useCategory(), { wrapper });
    const getItem = (key: string) => result.current.find((item) => item.key === key);

    getItem('profile')?.onClick?.();
    expect(mockNavigate).toHaveBeenLastCalledWith('/me/profile');

    getItem('setting')?.onClick?.();
    expect(mockNavigate).toHaveBeenLastCalledWith('/me/settings');
  });

  it('keeps the secondary navigation entries at the root in personal mode', () => {
    act(() => {
      useUserStore.setState({ isSignedIn: true });
    });

    const { result } = renderHook(() => useCategory(), { wrapper });
    const getItem = (key: string) => result.current.find((item) => item.key === key);

    getItem('agents')?.onClick?.();
    expect(mockNavigate).toHaveBeenLastCalledWith('/agents');

    getItem('tasks')?.onClick?.();
    expect(mockNavigate).toHaveBeenLastCalledWith('/tasks');

    getItem('marketplace')?.onClick?.();
    expect(mockNavigate).toHaveBeenLastCalledWith('/marketplace');
  });
});
