/**
 * Regression for the mobile search list row menu losing the agent's `name`.
 *
 * `AgentSearchList` renders the real desktop row menu hook. Before the fix the
 * hook only received `title`, so `agentRenameField` saw no `name` and renamed
 * the role `title` of an agent that actually shows `name`, leaving the visible
 * name unchanged. These tests drive the menu through the component and check
 * which field the rename writes.
 */
import type { SidebarAgentItem } from '@lobechat/types';
import { act, render } from '@testing-library/react';
import type { ReactNode } from 'react';
import { MemoryRouter } from 'react-router';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { AgentSearchList } from './AgentSearchList';

interface AgentMenuItem {
  key?: string;
  onClick?: (info: { domEvent: { stopPropagation: () => void } }) => void;
}

const mocks = vi.hoisted(() => ({
  menu: undefined as unknown as () => AgentMenuItem[],
  openRenameModal: vi.fn(),
  toast: { error: vi.fn(), info: vi.fn(), loading: vi.fn(), success: vi.fn(), warning: vi.fn() },
  updateAgentMeta: vi.fn(),
}));

vi.mock('@/features/HomeSidebar/Body/Agent/List/Item/Actions', () => ({
  default: ({ dropdownMenu }: { dropdownMenu: unknown }) => {
    mocks.menu =
      typeof dropdownMenu === 'function'
        ? (dropdownMenu as () => AgentMenuItem[])
        : () => dropdownMenu as AgentMenuItem[];
    return null;
  },
}));

// `react-lazy-load` waits for viewport measurement, which never happens in happy-dom.
vi.mock('react-lazy-load', () => ({
  default: ({ children }: { children: ReactNode }) => children,
}));

vi.mock('@lobehub/ui', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  toast: mocks.toast,
}));

vi.mock('@/components/RenameModal', () => ({ openRenameModal: mocks.openRenameModal }));

vi.mock('@/features/ResourcePermission/useResourceAccess', () => ({
  useResourceAccess: () => ({
    canEditResource: true,
    canManageResource: false,
    isAccessResolved: true,
  }),
}));

vi.mock('@/features/VisibilityConfirmContent', () => ({ default: () => null }));

vi.mock('@/hooks/usePermission', () => ({
  usePermission: () => ({ allowed: true, reason: '' }),
}));

vi.mock('@/hooks/useResourceManageable', () => ({ useResourceManageable: () => false }));

vi.mock('@/features/AgentDeleteConfirm', () => ({ confirmRemoveAgent: vi.fn() }));

vi.mock('@/features/HomeSidebar/Body/Agent/ModalProvider', () => ({
  useOptionalAgentModal: () => null,
}));

vi.mock('@/features/HomeSidebar/Body/Agent/useSidebarItemVisibility', () => ({
  useSidebarItemVisibility: () => ({
    isSidebarItemVisible: () => true,
    setSidebarItemVisible: vi.fn(),
  }),
}));

vi.mock('@/business/client/hooks/useActiveWorkspaceId', () => ({
  useActiveWorkspaceId: () => null,
}));

vi.mock('@/store/serverConfig', () => ({
  useServerConfigStore: (selector: (state: { isMobile: boolean }) => unknown) =>
    selector({ isMobile: true }),
}));

vi.mock('@/store/global', () => ({
  useGlobalStore: (selector: (state: { openAgentInNewWindow: () => void }) => unknown) =>
    selector({ openAgentInNewWindow: vi.fn() }),
}));

vi.mock('@/store/home', () => {
  const state = {
    addGroup: vi.fn(),
    agentGroups: [],
    agentLabels: [],
    duplicateAgent: vi.fn(),
    pinAgent: vi.fn(),
    pinItemForMe: vi.fn(),
    privateAgentGroups: [],
    privatePinnedAgents: [],
    pinnedAgents: [],
    recommendedAgentIds: [],
    removeAgent: vi.fn(),
    toggleAgentLabel: vi.fn(),
    ungroupedAgents: [],
    updateAgentGroup: vi.fn(),
    updateAgentMeta: mocks.updateAgentMeta,
    updateRecommendedAgents: vi.fn(),
  };

  return {
    useHomeStore: Object.assign((selector: (s: typeof state) => unknown) => selector(state), {
      getState: () => ({
        agentGroups: [],
        pinnedAgents: [],
        privateAgentGroups: [],
        privatePinnedAgents: [],
        refreshAgentList: vi.fn(async () => {}),
        ungroupedAgents: [],
      }),
    }),
  };
});

vi.mock('@/store/user', () => ({
  getUserStoreState: () => ({}),
  useUserStore: (
    selector?: (state: {
      preference: { sidebarHiddenAgentIds: string[] };
      userId: string;
      workspaceUserPreference: {
        sidebarAgentVisibilityOverrides: object;
        sidebarPinnedItemIds: string[];
      };
    }) => unknown,
  ) =>
    selector
      ? selector({
          preference: { sidebarHiddenAgentIds: [] },
          userId: 'user-1',
          workspaceUserPreference: {
            sidebarAgentVisibilityOverrides: {},
            sidebarPinnedItemIds: [],
          },
        })
      : {},
}));

vi.mock('@/store/user/selectors', () => ({
  userProfileSelectors: { userId: () => 'user-1' },
  workspaceUserSettingsSelectors: {
    sidebarPinnedItemIds: () => [],
    sidebarSetupPreview: () => null,
  },
}));

const agentItem: SidebarAgentItem = {
  avatar: null,
  backgroundColor: null,
  id: 'agt_mobile_1',
  name: '小艾',
  pinned: false,
  title: '分析师',
  type: 'agent',
  updatedAt: new Date(0),
  visibility: 'public',
};

const renderMenu = (item: SidebarAgentItem) => {
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <MemoryRouter>{children}</MemoryRouter>
  );

  render(
    <Wrapper>
      <AgentSearchList dataSource={[item]} />
    </Wrapper>,
  );

  return mocks.menu();
};

describe('AgentSearchList rename field', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('writes name and keeps the role title intact for a named agent', async () => {
    const items = renderMenu(agentItem);
    const rename = items.find((item) => item.key === 'rename');
    expect(rename).toBeDefined();

    act(() => {
      rename?.onClick?.({ domEvent: { stopPropagation: vi.fn() } });
    });

    expect(mocks.openRenameModal).toHaveBeenCalledTimes(1);
    const { defaultValue, onSave } = mocks.openRenameModal.mock.calls[0][0] as {
      defaultValue: string;
      onSave: (next: string) => Promise<void>;
    };
    expect(defaultValue).toBe('小艾');

    await act(async () => {
      await onSave('小艾二号');
    });

    expect(mocks.updateAgentMeta).toHaveBeenCalledWith('agt_mobile_1', { name: '小艾二号' });
    expect(mocks.updateAgentMeta.mock.calls[0][1]).not.toHaveProperty('title');
  });

  it('falls back to title for a legacy agent without a name', async () => {
    const items = renderMenu({ ...agentItem, name: null, title: '分析师' });
    const rename = items.find((item) => item.key === 'rename');
    expect(rename).toBeDefined();

    act(() => {
      rename?.onClick?.({ domEvent: { stopPropagation: vi.fn() } });
    });

    const { defaultValue, onSave } = mocks.openRenameModal.mock.calls[0][0] as {
      defaultValue: string;
      onSave: (next: string) => Promise<void>;
    };
    expect(defaultValue).toBe('分析师');

    await act(async () => {
      await onSave('新角色');
    });

    expect(mocks.updateAgentMeta).toHaveBeenCalledWith('agt_mobile_1', { title: '新角色' });
  });
});
