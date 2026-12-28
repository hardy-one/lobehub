import { render, screen } from '@testing-library/react';
import type { ReactNode } from 'react';
import { expect, it, vi } from 'vitest';

import MobileAgentProfile from './index';

vi.mock('react-router', () => ({
  useParams: () => ({ aid: 'agent-1' }),
}));

vi.mock('@/components/server/MobileNavLayout', () => ({
  default: ({ children }: { children: ReactNode }) => <main>{children}</main>,
}));

vi.mock('@/components/Skeleton/Profile', () => ({
  default: () => <div data-testid="profile-skeleton" />,
}));

vi.mock('@/features/AgentNotFound', () => ({
  AgentNotFoundGuard: ({ children }: { children: ReactNode }) => children,
}));

vi.mock('@/features/ResourcePermission/ResourceConfigAccessGate', () => ({
  default: ({ children }: { children: ReactNode }) => children,
}));

vi.mock('@/features/WideScreenContainer', () => ({
  default: ({ children }: { children: ReactNode }) => children,
}));

vi.mock('@/features/Workspace/useWorkspaceAwareNavigate', () => ({
  useWorkspaceAwareNavigate: () => vi.fn(),
}));

vi.mock('@/routes/(main)/agent/_layout/AgentIdSync', () => ({
  default: () => <div data-testid="agent-id-sync" />,
}));

vi.mock('@/routes/(main)/agent/profile/features/EditLockDriver', () => ({
  default: () => <div data-testid="edit-lock-driver" />,
}));

vi.mock('@/routes/(main)/agent/profile/features/ProfileEditor', () => ({
  default: () => <div data-testid="profile-editor" />,
}));

vi.mock('@/routes/(main)/agent/profile/features/ProfileHydration', () => ({
  default: () => <div data-testid="profile-hydration" />,
}));

vi.mock('@/routes/(main)/agent/profile/features/ProfileProvider', () => ({
  default: ({ children }: { children: ReactNode }) => (
    <div data-testid="profile-provider">{children}</div>
  ),
}));

it('mounts edit-lock and hydration drivers inside the profile provider', () => {
  render(<MobileAgentProfile />);

  const provider = screen.getByTestId('profile-provider');
  expect(screen.getByTestId('edit-lock-driver')).toBeInTheDocument();
  expect(provider).toContainElement(screen.getByTestId('edit-lock-driver'));
  expect(provider).toContainElement(screen.getByTestId('profile-hydration'));
});
