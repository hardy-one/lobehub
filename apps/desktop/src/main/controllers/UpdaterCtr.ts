import type { UpdateChannel, UpdaterState } from '@lobechat/electron-client-ipc';

import { BUILD_CHANNEL, UPDATE_CHANNEL } from '@/modules/updater/configs';
import { resolveUpdateEngineKind } from '@/modules/updater/engine';
import { createLogger } from '@/utils/logger';
import { macOS } from '@/utils/platform';

import { ControllerModule, IpcMethod } from './index';

const logger = createLogger('controllers:UpdaterCtr');

export default class UpdaterCtr extends ControllerModule {
  static override readonly groupName = 'autoUpdate';

  private getUpdaterManager() {
    return this.app.updaterManager
      ? Promise.resolve(this.app.updaterManager)
      : this.app.getUpdaterManager();
  }

  /**
   * Check for updates
   */
  @IpcMethod()
  async checkForUpdates() {
    logger.info('Check for updates requested');
    await (await this.getUpdaterManager()).checkForUpdates({ manual: true });
  }

  /**
   * Download update
   */
  @IpcMethod()
  async downloadUpdate() {
    logger.info('Download update requested');
    await (await this.getUpdaterManager()).downloadUpdate();
  }

  /**
   * Quit application and install update
   */
  @IpcMethod()
  async quitAndInstallUpdate() {
    logger.info('Quit and install update requested');
    (await this.getUpdaterManager()).installNow();
  }

  /**
   * Install update on next startup
   */
  @IpcMethod()
  async installLater() {
    logger.info('Install later requested');
    (await this.getUpdaterManager()).installLater();
  }

  @IpcMethod()
  async getUpdateChannel(): Promise<UpdateChannel> {
    return this.app.storeManager.get('updateChannel') ?? UPDATE_CHANNEL;
  }

  /**
   * Get the build-time channel (stable, canary, beta, or legacy nightly).
   * Used for display in About page to distinguish pre-release builds.
   */
  @IpcMethod()
  async getBuildChannel(): Promise<string> {
    const { BUILD_CHANNEL } = await import('@/modules/updater/configs');
    return BUILD_CHANNEL;
  }

  @IpcMethod()
  async setUpdateChannel(channel: UpdateChannel): Promise<void> {
    const validChannels = new Set<UpdateChannel>(['stable', 'canary', 'HARDY']);
    if (!validChannels.has(channel)) {
      logger.warn(`Invalid update channel: ${channel}, ignoring`);
      return;
    }

    if (macOS()) {
      const buildEngineKind = resolveUpdateEngineKind(
        BUILD_CHANNEL === 'HARDY' ? 'HARDY' : 'stable',
      );
      const targetEngineKind = resolveUpdateEngineKind(channel);

      if (buildEngineKind !== targetEngineKind) {
        logger.warn(
          `Cannot switch from ${BUILD_CHANNEL} to ${channel}: update engines do not match`,
        );
        return;
      }
    }

    logger.info(`Set update channel requested: ${channel}`);
    this.app.storeManager.set('updateChannel', channel);
    this.app.coreUpdateManager.switchChannel(channel);
    this.app.cliUpdateManager.switchChannel(channel);
    (await this.getUpdaterManager()).switchChannel(channel);
  }

  @IpcMethod()
  async getUpdaterState(): Promise<UpdaterState> {
    return (await this.getUpdaterManager()).getUpdaterState();
  }
}
