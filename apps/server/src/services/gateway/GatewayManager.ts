import debug from 'debug';

import {
  getBotFeatureBlockedMessage,
  isBotFeatureAccessAllowed,
} from '@/business/server/bot/featureAccess';
import { getServerDB } from '@/database/core/db-adaptor';
import type { DecryptedBotProvider } from '@/database/models/agentBotProvider';
import { AgentBotProviderModel } from '@/database/models/agentBotProvider';
import { getAgentRuntimeRedisClient } from '@/server/modules/AgentRuntime/redis';
import { KeyVaultsGateKeeper } from '@/server/modules/KeyVaultsEncrypt';
import {
  type BotPlatformRuntimeContext,
  buildRuntimeKey,
  type PlatformClient,
  type PlatformDefinition,
  resolveBotProviderConfig,
  resolveConnectionMode,
} from '@/server/services/bot/platforms';

import { isBotAsleep } from './botSleep';
import { BOT_RUNTIME_STATUSES, updateBotRuntimeStatus } from './runtimeStatus';

const log = debug('lobe-server:bot-gateway');

export interface GatewayManagerConfig {
  definitions: PlatformDefinition[];
}

export class GatewayManager {
  private clients = new Map<string, PlatformClient>();
  private lifecycle = 0;
  private running = false;
  private startPromise: Promise<void> | null = null;
  private stopping = false;
  private config: GatewayManagerConfig;

  private definitionByPlatform: Map<string, PlatformDefinition>;

  constructor(config: GatewayManagerConfig) {
    this.config = config;
    this.definitionByPlatform = new Map(this.config.definitions.map((e) => [e.id, e]));
  }

  get isRunning(): boolean {
    return this.running;
  }

  // ------------------------------------------------------------------
  // Lifecycle (call once)
  // ------------------------------------------------------------------

  async start(): Promise<void> {
    if (this.running) {
      log('GatewayManager already running, skipping');
      return;
    }

    // Two startup paths reach this method: the Next.js instrumentation hook and
    // the server launcher's HTTP call. They arrive within seconds of each other,
    // and both used to pass the `running` check while `sync()` was still awaiting
    // — every bot was connected twice as a result. Share one in-flight promise so
    // whichever path arrives first owns the startup and the other waits for it.
    if (this.startPromise) {
      log('GatewayManager start already in progress, joining');
      return this.startPromise;
    }

    this.stopping = false;
    const lifecycle = ++this.lifecycle;
    const startPromise = this.doStart(lifecycle).finally(() => {
      if (this.startPromise === startPromise) this.startPromise = null;
    });
    this.startPromise = startPromise;

    return startPromise;
  }

  private async doStart(lifecycle: number): Promise<void> {
    log('Starting GatewayManager');

    await this.sync(lifecycle).catch((err) => {
      console.error('[GatewayManager] Initial sync failed:', err);
    });

    if (!this.isActiveLifecycle(lifecycle)) {
      log('GatewayManager start was cancelled');
      return;
    }

    this.running = true;
    log('GatewayManager started with %d clients', this.clients.size);
  }

  async stop(): Promise<void> {
    log('Stopping GatewayManager');
    this.stopping = true;
    this.running = false;
    this.lifecycle += 1;
    this.startPromise = null;

    const clients = [...this.clients];
    this.clients.clear();

    const results = await Promise.allSettled(
      clients.map(async ([key, client]) => {
        log('Stopping client %s', key);
        await client.stop();
      }),
    );
    for (const result of results) {
      if (result.status === 'rejected') {
        console.error('[GatewayManager] Failed to stop client:', result.reason);
      }
    }

    log('GatewayManager stopped');
  }

  private isActiveLifecycle(lifecycle: number): boolean {
    return !this.stopping && this.lifecycle === lifecycle;
  }

  // ------------------------------------------------------------------
  // Client operations (point-to-point)
  // ------------------------------------------------------------------

  async startClient(platform: string, applicationId: string): Promise<void> {
    const lifecycle = this.lifecycle;

    // Starting a single client while the bulk sync is still connecting bots
    // could create a second client for the same key. Let the sync win.
    if (this.startPromise) {
      log('Waiting for in-flight start before starting client %s', platform);
      await this.startPromise.catch(() => {});
    }
    if (!this.isActiveLifecycle(lifecycle)) return;

    const key = buildRuntimeKey(platform, applicationId);

    // Stop existing if any
    const existing = this.clients.get(key);
    if (existing) {
      log('Stopping existing client %s before restart', key);
      await existing.stop();
      if (this.clients.get(key) === existing) this.clients.delete(key);
    }
    if (!this.isActiveLifecycle(lifecycle)) return;

    // Load from DB (system-wide single row — platform + applicationId is globally
    // unique; the caller is already authorized at the router boundary).
    const serverDB = await getServerDB();
    const gateKeeper = await KeyVaultsGateKeeper.initWithEnvKey();
    const provider = await AgentBotProviderModel.findEnabledByPlatformAndAppId(
      serverDB,
      platform,
      applicationId,
      gateKeeper,
    );
    if (!this.isActiveLifecycle(lifecycle)) return;

    if (!provider) {
      log('No enabled provider found for %s', key);
      return;
    }

    if (
      !(await isBotFeatureAccessAllowed({
        action: 'manage',
        applicationId,
        platform,
        userId: provider.userId,
        workspaceId: provider.workspaceId ?? undefined,
      }))
    ) {
      log('Feature access denied for %s', key);
      return;
    }
    if (!this.isActiveLifecycle(lifecycle)) return;

    const client = this.createClient(platform, provider);
    if (!client) {
      log('Unsupported platform: %s', platform);
      return;
    }

    if (await this.startTracked(key, client, lifecycle)) log('Started client %s', key);
  }

  async stopClient(platform: string, applicationId: string): Promise<void> {
    const key = buildRuntimeKey(platform, applicationId);
    const client = this.clients.get(key);
    if (!client) return;

    await client.stop();
    this.clients.delete(key);
    log('Stopped client %s', key);
  }

  /**
   * Register the client before awaiting `start()`. A slow start (WeCom waits for
   * its subscribe receipt) must stay reachable by `stopClient` / `stop`, or a
   * disable that races it finds nothing to stop and the connection comes up
   * afterwards, still receiving messages and displacing its replacement.
   */
  private async startTracked(
    key: string,
    client: PlatformClient,
    lifecycle: number,
  ): Promise<boolean> {
    if (!this.isActiveLifecycle(lifecycle)) return false;

    // A concurrent start may have registered a client while this one loaded.
    const raced = this.clients.get(key);
    if (raced && raced !== client) {
      log('Stopping client %s registered by a concurrent start', key);
      await raced.stop();
    }
    if (!this.isActiveLifecycle(lifecycle)) return false;

    this.clients.set(key, client);
    try {
      await client.start();
    } catch (error) {
      if (this.clients.get(key) === client) this.clients.delete(key);
      if (!this.isActiveLifecycle(lifecycle)) return false;
      throw error;
    }

    if (!this.isActiveLifecycle(lifecycle)) {
      if (this.clients.get(key) === client) this.clients.delete(key);
      await client.stop().catch((error) => {
        console.error('[GatewayManager] Failed to stop client after cancellation:', error);
      });
      return false;
    }

    return true;
  }

  // ------------------------------------------------------------------
  // DB sync
  // ------------------------------------------------------------------

  private async sync(lifecycle: number): Promise<void> {
    for (const platform of this.definitionByPlatform.keys()) {
      if (!this.isActiveLifecycle(lifecycle)) return;
      try {
        await this.syncPlatform(platform, lifecycle);
      } catch (error) {
        console.error('[GatewayManager] Sync error for %s:', platform, error);
      }
    }
  }

  private async syncPlatform(platform: string, lifecycle = this.lifecycle): Promise<void> {
    const serverDB = await getServerDB();
    const gateKeeper = await KeyVaultsGateKeeper.initWithEnvKey();
    const providers = await AgentBotProviderModel.findEnabledByPlatform(
      serverDB,
      platform,
      gateKeeper,
    );
    if (!this.isActiveLifecycle(lifecycle)) return;

    log('Sync: found %d enabled providers for %s', providers.length, platform);

    const activeKeys = new Set<string>();

    for (const provider of providers) {
      if (!this.isActiveLifecycle(lifecycle)) return;

      const { applicationId, credentials } = provider;
      const key = buildRuntimeKey(platform, applicationId);
      activeKeys.add(key);

      log('Sync: processing provider %s, hasCredentials=%s', key, !!credentials);

      if (
        !(await isBotFeatureAccessAllowed({
          applicationId,
          platform,
          userId: provider.userId,
          workspaceId: provider.workspaceId ?? undefined,
        }))
      ) {
        if (!this.isActiveLifecycle(lifecycle)) return;

        const existing = this.clients.get(key);
        if (existing) {
          await existing.stop();
          this.clients.delete(key);
        }
        // Keep the cached runtime snapshot in sync with the stop — otherwise
        // the channel UI keeps reporting a connected bot that was just
        // paid-gated. Mirrors the external-gateway and cron sync paths.
        await updateBotRuntimeStatus({
          applicationId,
          errorMessage: getBotFeatureBlockedMessage(
            platform,
            provider.workspaceId ? 'workspace' : 'personal',
          ),
          platform,
          status: BOT_RUNTIME_STATUSES.failed,
        });
        log('Sync: feature access denied for %s', key);
        continue;
      }
      if (!this.isActiveLifecycle(lifecycle)) return;

      // Webhook bots hold no connection, so only persistent ones are put to sleep.
      const definition = this.definitionByPlatform.get(platform);
      if (
        resolveConnectionMode(definition, provider.settings) !== 'webhook' &&
        (await isBotAsleep(platform, provider))
      ) {
        if (!this.isActiveLifecycle(lifecycle)) return;

        const asleep = this.clients.get(key);
        if (asleep) {
          await asleep.stop();
          this.clients.delete(key);
          // Platform clients record `disconnected` when they stop, overwriting
          // the `sleeping` label just written; ask again so it is restored.
          await isBotAsleep(platform, provider);
        }
        log('Sync: %s is asleep, not connecting', key);
        continue;
      }
      if (!this.isActiveLifecycle(lifecycle)) return;

      const existing = this.clients.get(key);
      if (existing) {
        log('Sync: client %s already running, skipping', key);
        continue;
      }

      try {
        const client = this.createClient(platform, provider);
        if (!client) {
          log('Sync: createClient returned null for %s', key);
          continue;
        }

        if (await this.startTracked(key, client, lifecycle)) {
          log('Sync: started client %s', key);
        }
      } catch (err) {
        log('Sync: failed to start client %s: %O', key, err);
      }
    }

    if (!this.isActiveLifecycle(lifecycle)) return;

    // Stop clients that are no longer in DB
    for (const [key, client] of this.clients) {
      if (!key.startsWith(`${platform}:`)) continue;
      if (activeKeys.has(key)) continue;

      log('Sync: client %s removed from DB, stopping', key);
      await client.stop();
      this.clients.delete(key);
    }
  }

  // ------------------------------------------------------------------
  // Factory
  // ------------------------------------------------------------------

  private createClient(platform: string, provider: DecryptedBotProvider): PlatformClient | null {
    const def = this.definitionByPlatform.get(platform);
    if (!def) {
      log('No definition registered for platform: %s', platform);
      return null;
    }

    const { config } = resolveBotProviderConfig(def, provider);

    const context: BotPlatformRuntimeContext = {
      appUrl: process.env.APP_URL,
      redisClient: getAgentRuntimeRedisClient() as any,
      userId: provider.userId,
    };

    return def.clientFactory.createClient(config, context);
  }
}

// ------------------------------------------------------------------
// Singleton
// ------------------------------------------------------------------

const globalForGateway = globalThis as unknown as { gatewayManager?: GatewayManager };

export function getGatewayManager(): GatewayManager | undefined {
  return globalForGateway.gatewayManager;
}

export function createGatewayManager(config: GatewayManagerConfig): GatewayManager {
  if (!globalForGateway.gatewayManager) {
    globalForGateway.gatewayManager = new GatewayManager(config);
  }
  return globalForGateway.gatewayManager;
}
