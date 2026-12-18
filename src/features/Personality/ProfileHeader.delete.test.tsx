import type { UserPersonalityDocument } from '@lobechat/types';
import type * as LobeUIModule from '@lobehub/ui';
import { fireEvent, render, screen } from '@testing-library/react';
import type { ReactNode } from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import ProfileHeader from './components/ProfileHeader';

const ui = vi.hoisted(() => ({
  confirmModal: vi.fn(),
  toast: { error: vi.fn(), success: vi.fn() },
}));

vi.mock('@lobehub/ui', async (importOriginal) => {
  const actual = await importOriginal<typeof LobeUIModule>();

  return {
    ...actual,
    Button: ({ children, onClick }: { children?: ReactNode; onClick?: () => void }) => (
      <button type={'button'} onClick={onClick}>
        {children}
      </button>
    ),
    confirmModal: ui.confirmModal,
    toast: ui.toast,
  };
});

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

const profile = {
  document: { conclusion: 'current' } as UserPersonalityDocument,
  metadata: null,
  metadataState: { pending: {}, typeSwitch: null },
  state: 'persistent',
  updatedAt: new Date('2026-12-01T10:00:00Z'),
  userId: 'u1',
  version: 1,
};

const renderHeader = (onDelete: () => Promise<void>) =>
  render(<ProfileHeader profile={profile} onDelete={onDelete} />);

beforeEach(() => {
  vi.clearAllMocks();
});

describe('ProfileHeader delete action', () => {
  it('opens a danger-styled confirmation describing the consequence', () => {
    renderHeader(async () => {});

    fireEvent.click(screen.getByText('personality.delete.action'));

    expect(ui.confirmModal).toHaveBeenCalledTimes(1);
    const config = ui.confirmModal.mock.calls[0][0];
    expect(config.title).toBe('personality.delete.title');
    expect(config.content).toBe('personality.delete.confirm');
    expect(config.okButtonProps).toEqual({ danger: true });
  });

  it('does not call the delete mutation when the confirmation is cancelled', async () => {
    const onDelete = vi.fn().mockResolvedValue(undefined);
    renderHeader(onDelete);

    fireEvent.click(screen.getByText('personality.delete.action'));
    const config = ui.confirmModal.mock.calls[0][0];
    // Cancelling simply leaves onOk uncalled.
    expect(config.onOk).toBeTypeOf('function');

    expect(onDelete).not.toHaveBeenCalled();
    expect(ui.toast.success).not.toHaveBeenCalled();
  });

  it('calls the delete mutation only after the user confirms', async () => {
    const onDelete = vi.fn().mockResolvedValue(undefined);
    renderHeader(onDelete);

    fireEvent.click(screen.getByText('personality.delete.action'));
    await ui.confirmModal.mock.calls[0][0].onOk();

    expect(onDelete).toHaveBeenCalledTimes(1);
    expect(ui.toast.success).toHaveBeenCalledWith('personality.delete.success');
  });

  it('shows a readable error and does not report success when deletion fails', async () => {
    const onDelete = vi.fn().mockRejectedValue(new Error('network down'));
    renderHeader(onDelete);

    fireEvent.click(screen.getByText('personality.delete.action'));
    await expect(ui.confirmModal.mock.calls[0][0].onOk()).rejects.toThrow('network down');

    expect(ui.toast.error).toHaveBeenCalledWith('personality.delete.error');
    expect(ui.toast.success).not.toHaveBeenCalled();
  });
});
