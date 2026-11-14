import type { QQApiClient } from './api';
import type {
  QQGatewayHelloData,
  QQGatewayPayload,
  QQGatewayReadyData,
  QQGatewayUrlResponse,
} from './types';
import { QQ_INTENTS, QQ_WS_OP_CODES } from './types';

export type GatewayLogger = (...args: any[]) => void;

// Default no-op logger
const noop: GatewayLogger = () => {};

const RECONNECT_BASE_DELAY_MS = 1000;
const RECONNECT_MAX_DELAY_MS = 60_000;
const MAX_RECONNECT_ATTEMPTS = 10;

// Heartbeat interval bounds — sanitize values from gateway to avoid unbounded timers
const HEARTBEAT_MIN_INTERVAL_MS = 1_000;
const HEARTBEAT_MAX_INTERVAL_MS = 300_000;
const HEARTBEAT_DEFAULT_INTERVAL_MS = 45_000;

/**
 * Default intents for message-handling bots:
 * - PUBLIC_GUILD_MESSAGES: @bot mentions in public guild channels
 * - DIRECT_MESSAGE: Direct messages
 * - GROUP_AND_C2C_EVENT: Group and C2C (friend) messages
 */
const DEFAULT_INTENTS =
  QQ_INTENTS.PUBLIC_GUILD_MESSAGES | QQ_INTENTS.DIRECT_MESSAGE | QQ_INTENTS.GROUP_AND_C2C_EVENT;

export interface QQGatewayOptions {
  /** AbortSignal to cancel the gateway connection */
  abortSignal?: AbortSignal;
  /** Duration in ms before the connection auto-closes (caller restarts) */
  durationMs?: number;
  /** Bitmask of intents to subscribe to */
  intents?: number;
  /** Optional logger function (defaults to no-op) */
  log?: GatewayLogger;
  /** Shard configuration [shard_id, total_shards] */
  shard?: [number, number];
  /** URL to forward dispatch events to (POST) */
  webhookUrl: string;
}

/**
 * Manages a persistent WebSocket connection to the QQ Bot Gateway.
 *
 * Lifecycle: connect → Hello → Identify → Ready → heartbeat loop + event dispatch.
 * Supports resume on disconnect using stored session_id + seq.
 */
export class QQGatewayConnection {
  private readonly api: QQApiClient;
  private readonly intents: number;
  private readonly log: GatewayLogger;
  private readonly shard: [number, number];
  private readonly webhookUrl: string;
  private readonly abortSignal?: AbortSignal;
  private readonly durationMs?: number;

  private ws: WebSocket | null = null;
  private sessionId: string | null = null;
  private seq: number | null = null;
  private heartbeatTimer: ReturnType<typeof setInterval> | null = null;
  private heartbeatJitterTimer: ReturnType<typeof setTimeout> | null = null;
  private heartbeatSocket: WebSocket | null = null;
  private heartbeatAcked = true;
  private reconnectAttempts = 0;
  private gatewayUrl: string | null = null;
  private resumeGatewayUrl: string | null = null;
  private closed = false;
  private hasConnected = false;

  constructor(api: QQApiClient, options: QQGatewayOptions) {
    this.api = api;
    this.intents = options.intents ?? DEFAULT_INTENTS;
    this.log = options.log ?? noop;
    this.shard = options.shard ?? [0, 1];
    this.webhookUrl = options.webhookUrl;
    this.abortSignal = options.abortSignal;
    this.durationMs = options.durationMs;
  }

  /**
   * Start the gateway connection. Resolves once the READY event is received.
   * Rejects if the initial connection or identification fails.
   */
  async connect(): Promise<void> {
    if (this.abortSignal?.aborted) return;

    // Fetch gateway URL
    const gatewayInfo: QQGatewayUrlResponse = await this.api.getGatewayUrl();
    this.gatewayUrl = gatewayInfo.url;

    this.log('Gateway URL: %s (shards: %d)', this.gatewayUrl, gatewayInfo.shards ?? 1);

    return this.openConnection(this.gatewayUrl, false);
  }

  /**
   * Gracefully close the gateway connection.
   */
  close(): void {
    this.closed = true;
    this.stopHeartbeat();
    if (this.ws) {
      this.ws.close(1000, 'Client shutdown');
      this.ws = null;
    }
  }

  // ---------- Connection Management ----------

  private openConnection(url: string, isResume: boolean): Promise<void> {
    return new Promise<void>((resolve, reject) => {
      if (this.abortSignal?.aborted || this.closed) {
        resolve();
        return;
      }

      const ws = new WebSocket(url);
      this.ws = ws;

      let resolved = false;
      // A socket's own failure, so a late close reports the error that belongs to it instead of
      // whatever a newer socket recorded meanwhile.
      let openError: Error | null = null;
      const fail = (error: Error) => {
        openError ??= error;
      };

      const onAbort = () => {
        this.close();
        if (!resolved) {
          resolved = true;
          resolve();
        }
      };

      this.abortSignal?.addEventListener('abort', onAbort, { once: true });

      ws.addEventListener('open', () => {
        this.log('WebSocket connected (resume=%s)', isResume);
        this.reconnectAttempts = 0;
      });

      ws.addEventListener('message', (event) => {
        const data =
          typeof event.data === 'string'
            ? event.data
            : new TextDecoder().decode(event.data as ArrayBuffer);
        let payload: QQGatewayPayload;
        try {
          payload = JSON.parse(data);
        } catch {
          this.log('Failed to parse gateway message: %s', data);
          return;
        }

        this.handlePayload(
          payload,
          ws,
          isResume,
          (err?: Error) => {
            if (resolved) return;
            resolved = true;
            if (err) reject(err);
            else resolve();
          },
          fail,
        );
      });

      ws.addEventListener('close', (event) => {
        this.log('WebSocket closed: code=%d reason=%s', event.code, event.reason);
        // Drop the reference before reconnect so a stale timer cannot close the next socket.
        if (this.ws === ws) this.ws = null;
        this.stopHeartbeat(ws);
        this.abortSignal?.removeEventListener('abort', onAbort);

        if (!resolved) {
          resolved = true;
          const error = openError;

          if (error) {
            reject(error);
          } else if (this.closed || this.abortSignal?.aborted || this.hasConnected) {
            resolve();
          } else {
            reject(
              new Error(
                `QQ gateway socket closed before ${isResume ? 'RESUMED' : 'READY'}: ` +
                  `code=${event.code} reason=${event.reason || 'unknown'}`,
              ),
            );
          }
        }

        if (this.hasConnected && !this.closed && !this.abortSignal?.aborted) {
          this.attemptReconnect();
        }
      });

      ws.addEventListener('error', (event) => {
        this.log('WebSocket error: %O', event);
        if (!resolved) {
          resolved = true;
          reject(new Error('WebSocket connection failed'));
        }
      });

      // Auto-close after durationMs
      if (this.durationMs) {
        setTimeout(() => {
          if (!this.closed && !this.abortSignal?.aborted) {
            this.log('Duration elapsed (%dms), closing', this.durationMs);
            this.close();
          }
        }, this.durationMs);
      }
    });
  }

  // ---------- Payload Handling ----------

  private handlePayload(
    payload: QQGatewayPayload,
    ws: WebSocket,
    isResume: boolean,
    onReady: (err?: Error) => void,
    fail: (error: Error) => void,
  ): void {
    // Track sequence number for heartbeat and resume
    if (payload.s !== undefined && payload.s !== null) {
      this.seq = payload.s;
    }

    switch (payload.op) {
      case QQ_WS_OP_CODES.HELLO: {
        this.handleHello(payload.d as QQGatewayHelloData, ws, isResume, fail);
        break;
      }

      case QQ_WS_OP_CODES.DISPATCH: {
        this.handleDispatch(payload, onReady);
        break;
      }

      case QQ_WS_OP_CODES.HEARTBEAT_ACK: {
        // Only the socket that owns the heartbeat may answer it.
        if (this.heartbeatSocket === ws) this.heartbeatAcked = true;
        break;
      }

      case QQ_WS_OP_CODES.RECONNECT: {
        this.log('Server requested reconnect');
        this.ws?.close(4000, 'Server reconnect');
        break;
      }

      case QQ_WS_OP_CODES.INVALID_SESSION: {
        const canResume = payload.d === true;
        this.log('Invalid session (canResume=%s)', canResume);
        if (!canResume) {
          // Clear session — must re-identify
          this.sessionId = null;
          this.seq = null;
        }
        this.ws?.close(4000, 'Invalid session');
        break;
      }

      case QQ_WS_OP_CODES.HEARTBEAT: {
        // Server may request an immediate heartbeat
        this.sendHeartbeat(ws);
        break;
      }

      default: {
        this.log('Unhandled OP code: %d', payload.op);
      }
    }
  }

  private handleHello(
    data: QQGatewayHelloData,
    ws: WebSocket,
    isResume: boolean,
    fail: (error: Error) => void,
  ): void {
    // Clamp gateway-provided interval into a safe range to prevent resource exhaustion
    const rawInterval = data.heartbeat_interval;
    const safeInterval = Number.isFinite(rawInterval)
      ? Math.min(Math.max(rawInterval, HEARTBEAT_MIN_INTERVAL_MS), HEARTBEAT_MAX_INTERVAL_MS)
      : HEARTBEAT_DEFAULT_INTERVAL_MS;

    this.log('Hello received, heartbeat_interval=%dms (effective=%dms)', rawInterval, safeInterval);
    this.startHeartbeat(safeInterval, ws);

    if (isResume && this.sessionId) {
      this.sendResume(ws, fail);
    } else {
      this.sendIdentify(ws, fail);
    }
  }

  private handleDispatch(payload: QQGatewayPayload, onReady: (err?: Error) => void): void {
    const eventType = payload.t;

    if (eventType === 'READY') {
      const readyData = payload.d as QQGatewayReadyData;
      this.sessionId = readyData.session_id;
      this.hasConnected = true;
      this.log('Ready: session_id=%s user=%s', this.sessionId, readyData.user?.username);
      onReady();
      return;
    }

    if (eventType === 'RESUMED') {
      this.hasConnected = true;
      this.log('Session resumed');
      onReady();
      return;
    }

    // Forward all other dispatch events to the webhook URL
    this.forwardEvent(payload);
  }

  // ---------- Send Operations ----------

  private sendIdentify(ws: WebSocket, fail: (error: Error) => void): void {
    this.api
      .getAccessToken()
      .then((token) => {
        const identifyPayload: QQGatewayPayload = {
          d: {
            intents: this.intents,
            properties: {
              $browser: 'lobehub-gateway',
              $device: 'lobehub-gateway',
              $os: 'linux',
            },
            shard: this.shard,
            token: `QQBot ${token}`,
          },
          op: QQ_WS_OP_CODES.IDENTIFY,
        };

        this.send(identifyPayload, ws);
        this.log('Identify sent (intents=%d, shard=%o)', this.intents, this.shard);
      })
      .catch((err) => {
        this.log('Failed to get access token for identify: %O', err);
        fail(err instanceof Error ? err : new Error('Failed to get access token for identify'));
        ws.close(4000, 'Identify failed');
      });
  }

  private sendResume(ws: WebSocket, fail: (error: Error) => void): void {
    this.api
      .getAccessToken()
      .then((token) => {
        const resumePayload: QQGatewayPayload = {
          d: {
            seq: this.seq,
            session_id: this.sessionId,
            token: `QQBot ${token}`,
          },
          op: QQ_WS_OP_CODES.RESUME,
        };

        this.send(resumePayload, ws);
        this.log('Resume sent (session_id=%s, seq=%d)', this.sessionId, this.seq);
      })
      .catch((err) => {
        this.log('Failed to get access token for resume: %O', err);
        fail(err instanceof Error ? err : new Error('Failed to get access token for resume'));
        ws.close(4000, 'Resume failed');
      });
  }

  private sendHeartbeat(ws: WebSocket | null): boolean {
    return this.send({ d: this.seq, op: QQ_WS_OP_CODES.HEARTBEAT }, ws);
  }

  private send(payload: QQGatewayPayload, ws: WebSocket | null = this.ws): boolean {
    if (ws?.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify(payload));
      return true;
    }
    return false;
  }

  // ---------- Heartbeat ----------

  private startHeartbeat(intervalMs: number, ws: WebSocket): void {
    this.stopHeartbeat();
    this.heartbeatAcked = true;
    this.heartbeatSocket = ws;

    // Send first heartbeat after a random jitter (as per spec)
    const jitter = Math.random() * intervalMs;
    this.heartbeatJitterTimer = setTimeout(() => {
      this.heartbeatJitterTimer = null;

      // The socket may have gone away while waiting for the jitter.
      if (this.closed || this.abortSignal?.aborted) return;
      if (this.heartbeatSocket !== ws || ws.readyState !== WebSocket.OPEN) return;

      this.heartbeatAcked = false;
      this.sendHeartbeat(ws);

      this.heartbeatTimer = setInterval(() => {
        if (this.closed || this.abortSignal?.aborted) {
          this.stopHeartbeat(ws);
          return;
        }

        // Timer outlived its socket — do not touch the current connection.
        if (this.heartbeatSocket !== ws || ws.readyState !== WebSocket.OPEN) {
          this.stopHeartbeat(ws);
          return;
        }

        if (!this.heartbeatAcked) {
          this.stopHeartbeat(ws);
          this.log('Heartbeat ACK missed — zombie connection, reconnecting');
          ws.close(4000, 'Heartbeat timeout');
          return;
        }

        this.heartbeatAcked = false;
        this.sendHeartbeat(ws);
      }, intervalMs);
    }, jitter);
  }

  private stopHeartbeat(ws?: WebSocket): void {
    // A late close event from a previous socket must not stop the current heartbeat.
    if (ws && this.heartbeatSocket !== ws) return;

    if (this.heartbeatJitterTimer) {
      clearTimeout(this.heartbeatJitterTimer);
      this.heartbeatJitterTimer = null;
    }
    if (this.heartbeatTimer) {
      clearInterval(this.heartbeatTimer);
      this.heartbeatTimer = null;
    }
    this.heartbeatSocket = null;
  }

  // ---------- Event Forwarding ----------

  private forwardEvent(payload: QQGatewayPayload): void {
    // Construct a webhook-compatible payload:
    // The handleWebhook() expects { op: 0, t: eventType, d: eventData, id, s }
    const webhookPayload = {
      d: payload.d,
      id: payload.id || `gw_${Date.now()}`,
      op: 0,
      s: payload.s,
      t: payload.t,
    };

    const body = JSON.stringify(webhookPayload);
    fetch(this.webhookUrl, {
      body,
      headers: this.api.webhookHeaders(body),
      redirect: 'error',
      method: 'POST',
      signal: AbortSignal.timeout(30_000),
    }).catch((err) => {
      this.log('Failed to forward event %s to webhook: %O', payload.t, err);
    });
  }

  // ---------- Reconnection ----------

  private attemptReconnect(): void {
    if (this.reconnectAttempts >= MAX_RECONNECT_ATTEMPTS) {
      this.log('Max reconnect attempts reached (%d), giving up', MAX_RECONNECT_ATTEMPTS);
      return;
    }

    this.reconnectAttempts++;
    const delay = Math.min(
      RECONNECT_BASE_DELAY_MS * 2 ** (this.reconnectAttempts - 1),
      RECONNECT_MAX_DELAY_MS,
    );

    this.log(
      'Reconnecting in %dms (attempt %d/%d)',
      delay,
      this.reconnectAttempts,
      MAX_RECONNECT_ATTEMPTS,
    );

    setTimeout(() => {
      if (this.closed || this.abortSignal?.aborted) return;

      const canResume = !!this.sessionId;
      const url = canResume && this.resumeGatewayUrl ? this.resumeGatewayUrl : this.gatewayUrl;

      if (!url) {
        this.log('No gateway URL available for reconnect');
        return;
      }

      this.openConnection(url, canResume).catch((err) => {
        this.log('Reconnect failed: %O', err);
      });
    }, delay);
  }
}
