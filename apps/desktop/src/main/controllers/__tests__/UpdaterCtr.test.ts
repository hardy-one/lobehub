import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { App } from '@/core/App';

import UpdaterCtr from '../UpdaterCtr';

vi.mock('@/modules/updater/configs', () => ({
  get BUILD_CHANNEL() {
    return updaterConfigMock.BUILD_CHANNEL;
  },
  UPDATE_CHANNEL: 'stable',
}));

const { ipcMainHandleMock, isMacOSMock, resolveUpdateEngineKindMock, updaterConfigMock } =
  vi.hoisted(() => ({
    ipcMainHandleMock: vi.fn(),
    isMacOSMock: vi.fn(() => false),
    resolveUpdateEngineKindMock: vi.fn((channel: 'canary' | 'stable' | 'HARDY') =>
      channel === 'HARDY' ? 'electron-updater' : 'sparkle',
    ),
    updaterConfigMock: {
      BUILD_CHANNEL: 'stable',
    },
  }));

vi.mock('electron', () => ({
  ipcMain: {
    handle: ipcMainHandleMock,
  },
}));
vi.mock('@/modules/updater/engine', () => ({
  resolveUpdateEngineKind: resolveUpdateEngineKindMock,
}));
vi.mock('@/utils/platform', () => ({
  macOS: isMacOSMock,
}));

// Mock App and its dependencies
const mockCheckForUpdates = vi.fn();
const mockDownloadUpdate = vi.fn();
const mockInstallNow = vi.fn();
const mockInstallLater = vi.fn();
const mockGetUpdaterState = vi.fn();
const mockRendererSwitchChannel = vi.fn();
const mockSwitchChannel = vi.fn();
const mockStoreGet = vi.fn();
const mockStoreSet = vi.fn();

const mockCliSwitchChannel = vi.fn();

const mockApp = {
  cliUpdateManager: {
    switchChannel: mockCliSwitchChannel,
  },
  coreUpdateManager: {
    switchChannel: mockRendererSwitchChannel,
  },
  storeManager: {
    get: mockStoreGet,
    set: mockStoreSet,
  },
  updaterManager: {
    checkForUpdates: mockCheckForUpdates,
    downloadUpdate: mockDownloadUpdate,
    getUpdaterState: mockGetUpdaterState,
    installNow: mockInstallNow,
    installLater: mockInstallLater,
    switchChannel: mockSwitchChannel,
  },
} as unknown as App;

describe('UpdaterCtr', () => {
  let updaterCtr: UpdaterCtr;

  beforeEach(() => {
    vi.clearAllMocks();
    ipcMainHandleMock.mockClear();
    mockStoreGet.mockReset();
    mockStoreSet.mockReset();
    isMacOSMock.mockReturnValue(false);
    resolveUpdateEngineKindMock.mockClear();
    updaterConfigMock.BUILD_CHANNEL = 'stable';
    updaterCtr = new UpdaterCtr(mockApp);
  });

  describe('checkForUpdates', () => {
    it('should call updaterManager.checkForUpdates', async () => {
      await updaterCtr.checkForUpdates();
      expect(mockCheckForUpdates).toHaveBeenCalled();
    });
  });

  describe('downloadUpdate', () => {
    it('should call updaterManager.downloadUpdate', async () => {
      await updaterCtr.downloadUpdate();
      expect(mockDownloadUpdate).toHaveBeenCalled();
    });
  });

  describe('quitAndInstallUpdate', () => {
    it('should call updaterManager.installNow', async () => {
      await updaterCtr.quitAndInstallUpdate();
      expect(mockInstallNow).toHaveBeenCalled();
    });
  });

  describe('installLater', () => {
    it('should call updaterManager.installLater', async () => {
      await updaterCtr.installLater();
      expect(mockInstallLater).toHaveBeenCalled();
    });
  });

  describe('update channel', () => {
    it('should return stored update channel', async () => {
      mockStoreGet.mockReturnValueOnce('canary');

      await expect(updaterCtr.getUpdateChannel()).resolves.toBe('canary');
    });

    it('should return default update channel when store is empty', async () => {
      mockStoreGet.mockReturnValueOnce(undefined);

      await expect(updaterCtr.getUpdateChannel()).resolves.toBe('stable');
    });

    it('should keep canary input unchanged', async () => {
      await updaterCtr.setUpdateChannel('canary');

      expect(mockStoreSet).toHaveBeenCalledWith('updateChannel', 'canary');
      expect(mockRendererSwitchChannel).toHaveBeenCalledWith('canary');
      expect(mockCliSwitchChannel).toHaveBeenCalledWith('canary');
      expect(mockSwitchChannel).toHaveBeenCalledWith('canary');
    });

    it('should accept Hardy channel', async () => {
      await updaterCtr.setUpdateChannel('HARDY');

      expect(mockStoreSet).toHaveBeenCalledWith('updateChannel', 'HARDY');
      expect(mockSwitchChannel).toHaveBeenCalledWith('HARDY');
    });

    it('should reject a cross-engine channel on macOS', async () => {
      isMacOSMock.mockReturnValue(true);

      await updaterCtr.setUpdateChannel('HARDY');

      expect(mockStoreSet).not.toHaveBeenCalled();
      expect(mockRendererSwitchChannel).not.toHaveBeenCalled();
      expect(mockCliSwitchChannel).not.toHaveBeenCalled();
      expect(mockSwitchChannel).not.toHaveBeenCalled();
    });

    it('should reject a Sparkle channel on a macOS HARDY build', async () => {
      isMacOSMock.mockReturnValue(true);
      updaterConfigMock.BUILD_CHANNEL = 'HARDY';

      await updaterCtr.setUpdateChannel('stable');

      expect(mockStoreSet).not.toHaveBeenCalled();
      expect(mockSwitchChannel).not.toHaveBeenCalled();
    });

    it('should allow a same-engine channel switch on macOS', async () => {
      isMacOSMock.mockReturnValue(true);

      await updaterCtr.setUpdateChannel('canary');

      expect(mockStoreSet).toHaveBeenCalledWith('updateChannel', 'canary');
      expect(mockSwitchChannel).toHaveBeenCalledWith('canary');
    });

    it('should ignore invalid legacy input', async () => {
      await updaterCtr.setUpdateChannel(
        'nightly' as unknown as Parameters<UpdaterCtr['setUpdateChannel']>[0],
      );

      expect(mockStoreSet).not.toHaveBeenCalled();
      expect(mockRendererSwitchChannel).not.toHaveBeenCalled();
      expect(mockSwitchChannel).not.toHaveBeenCalled();
    });
  });

  // Test error handling
  describe('error handling', () => {
    it('should handle errors when checking for updates', async () => {
      const error = new Error('Network error');
      mockCheckForUpdates.mockRejectedValueOnce(error);

      // Since the controller does not explicitly handle and return errors, we only verify that the call occurs and the error propagates correctly
      await expect(updaterCtr.checkForUpdates()).rejects.toThrow(error);
    });

    it('should handle errors when downloading updates', async () => {
      const error = new Error('Download failed');
      mockDownloadUpdate.mockRejectedValueOnce(error);

      await expect(updaterCtr.downloadUpdate()).rejects.toThrow(error);
    });
  });
});
