import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { QQApiClient } from './api';
import { verifyWebhookRequest } from './crypto';
import type { QQGatewayOptions } from './gateway';
import { QQGatewayConnection } from './gateway';
import { QQ_WS_OP_CODES } from './types';

// ---- Mock WebSocket ----

class MockWebSocket {
  static OPEN = 1;
  static CLOSED = 3;
  static instances: MockWebSocket[] = [];

  readyState = MockWebSocket.OPEN;
  url: string;
  private listeners: Map<string, Array<(...args: any[]) => void>> = new Map();
  sentMessages: string[] = [];

  constructor(url: string) {
    this.url = url;
    MockWebSocket.instances.push(this);
    // Simulate async open
    setTimeout(() => this.emit('open', {}), 0);
  }

  addEventListener(event: string, fn: (...args: any[]) => void) {
    const list = this.listeners.get(event) || [];
    list.push(fn);
    this.listeners.set(event, list);
  }

  removeEventListener(event: string, fn: (...args: any[]) => void) {
    const list = this.listeners.get(event) || [];
    this.listeners.set(
      event,
      list.filter((f) => f !== fn),
    );
  }

  send(data: string) {
    this.sentMessages.push(data);
  }

  close(code?: number, reason?: string) {
    this.readyState = MockWebSocket.CLOSED;
    this.emit('close', { code: code ?? 1000, reason: reason ?? '' });
  }

  // Test helpers
  emit(event: string, data: any) {
    const list = this.listeners.get(event) || [];
    for (const fn of list) fn(data);
  }

  simulateMessage(payload: Record<string, any>) {
    this.emit('message', { data: JSON.stringify(payload) });
  }

  getLastSentPayload(): Record<string, any> | undefined {
    const last = this.sentMessages.at(-1);
    return last ? JSON.parse(last) : undefined;
  }
}

// ---- Mock API Client ----

function createMockApi() {
  const api = new QQApiClient('test_app', 'secret');
  vi.spyOn(api, 'getAccessToken').mockResolvedValue('mock_access_token');
  vi.spyOn(api, 'getGatewayUrl').mockResolvedValue({ url: 'wss://mock-gateway.qq.com/websocket/' });
  return api;
}

const createReadyPayload = () => ({
  d: {
    session_id: 'sess_1',
    shard: [0, 1],
    user: { bot: true, id: 'bot_1', username: 'TestBot' },
    version: 1,
  },
  op: QQ_WS_OP_CODES.DISPATCH,
  s: 1,
  t: 'READY',
});

// ---- Tests ----

describe('QQGatewayConnection', () => {
  beforeEach(() => {
    MockWebSocket.instances = [];
    vi.stubGlobal('WebSocket', MockWebSocket);
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('ok', { status: 200 })));
    vi.useFakeTimers({ shouldAdvanceTime: true });
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  function createConnection(overrides?: Partial<QQGatewayOptions>) {
    const api = createMockApi();
    const options: QQGatewayOptions = {
      log: vi.fn(),
      webhookUrl: 'http://localhost:3000/api/agent/webhooks/qq/test_app',
      ...overrides,
    };
    const conn = new QQGatewayConnection(api, options);
    return { api, conn, options };
  }

  async function connectAndGetWs(overrides?: Partial<QQGatewayOptions>) {
    const result = createConnection(overrides);
    const connectPromise = result.conn.connect();

    // Let the WebSocket open
    await vi.advanceTimersByTimeAsync(10);

    const ws = MockWebSocket.instances[0];
    return { ...result, connectPromise, ws };
  }

  describe('connect', () => {
    it('should fetch gateway URL and open WebSocket', async () => {
      const { api, connectPromise, ws } = await connectAndGetWs();

      expect(api.getGatewayUrl).toHaveBeenCalled();
      expect(ws.url).toBe('wss://mock-gateway.qq.com/websocket/');

      // Simulate Hello → Identify → Ready
      ws.simulateMessage({ op: QQ_WS_OP_CODES.HELLO, d: { heartbeat_interval: 45000 } });
      await vi.advanceTimersByTimeAsync(10);

      ws.simulateMessage(createReadyPayload());

      await connectPromise;
    });

    it('should send Identify after receiving Hello', async () => {
      const { connectPromise, ws } = await connectAndGetWs();

      ws.simulateMessage({ op: QQ_WS_OP_CODES.HELLO, d: { heartbeat_interval: 45000 } });
      await vi.advanceTimersByTimeAsync(10);

      const identifyPayload = ws.getLastSentPayload();
      expect(identifyPayload?.op).toBe(QQ_WS_OP_CODES.IDENTIFY);
      expect(identifyPayload?.d.token).toBe('QQBot mock_access_token');
      expect(identifyPayload?.d.intents).toBeTypeOf('number');
      expect(identifyPayload?.d.shard).toEqual([0, 1]);

      // Complete the connection
      ws.simulateMessage(createReadyPayload());
      await connectPromise;
    });

    it('should resolve when abortSignal is already aborted', async () => {
      const abort = new AbortController();
      abort.abort();
      const { conn } = createConnection({ abortSignal: abort.signal });
      await conn.connect(); // Should resolve immediately
    });

    it('should reject when identify fails before READY', async () => {
      const { api, connectPromise, ws } = await connectAndGetWs();
      vi.mocked(api.getAccessToken).mockRejectedValueOnce(new Error('bad token'));
      const rejection = expect(connectPromise).rejects.toThrow('bad token');

      ws.simulateMessage({ op: QQ_WS_OP_CODES.HELLO, d: { heartbeat_interval: 45000 } });
      await vi.advanceTimersByTimeAsync(10);

      await rejection;
    });
  });

  describe('heartbeat', () => {
    it('should send heartbeat after jittered interval', async () => {
      const { connectPromise, ws } = await connectAndGetWs();

      ws.simulateMessage({ op: QQ_WS_OP_CODES.HELLO, d: { heartbeat_interval: 45000 } });
      await vi.advanceTimersByTimeAsync(10);

      // Complete READY
      ws.simulateMessage(createReadyPayload());
      await connectPromise;

      // Advance past jitter + interval to trigger heartbeat
      await vi.advanceTimersByTimeAsync(50000);

      const heartbeats = ws.sentMessages
        .map((m) => JSON.parse(m))
        .filter((p) => p.op === QQ_WS_OP_CODES.HEARTBEAT);

      expect(heartbeats.length).toBeGreaterThanOrEqual(1);
      expect(heartbeats[0].d).toBe(1); // seq from READY
    });

    it('should handle heartbeat ACK', async () => {
      const { connectPromise, ws } = await connectAndGetWs();

      ws.simulateMessage({ op: QQ_WS_OP_CODES.HELLO, d: { heartbeat_interval: 45000 } });
      await vi.advanceTimersByTimeAsync(10);

      ws.simulateMessage(createReadyPayload());
      await connectPromise;

      // Send heartbeat ACK
      ws.simulateMessage({ op: QQ_WS_OP_CODES.HEARTBEAT_ACK });
      // Should not crash — just marks ACK as received
    });

    it('should not let a timer from a dropped socket close the reconnected one', async () => {
      // Long jitter so the socket can drop before the first heartbeat is scheduled.
      vi.spyOn(Math, 'random').mockReturnValue(0.9);
      const log = vi.fn();
      const api = createMockApi();
      const conn = new QQGatewayConnection(api, {
        log,
        webhookUrl: 'http://localhost:3000/api/agent/webhooks/qq/test_app',
      });

      const connectPromise = conn.connect();
      await vi.advanceTimersByTimeAsync(10);

      const ws1 = MockWebSocket.instances[0];
      ws1.simulateMessage({ op: QQ_WS_OP_CODES.HELLO, d: { heartbeat_interval: 45000 } });
      ws1.simulateMessage(createReadyPayload());
      await connectPromise;

      // Server drops the session before the jittered heartbeat fires.
      ws1.emit('close', { code: 4009, reason: 'Session timed out' });

      await vi.advanceTimersByTimeAsync(1500);
      const ws2 = MockWebSocket.instances.at(-1)!;
      expect(ws2).not.toBe(ws1);
      ws2.simulateMessage({ op: QQ_WS_OP_CODES.HELLO, d: { heartbeat_interval: 45000 } });
      ws2.simulateMessage(createReadyPayload());

      for (let i = 0; i < 3; i++) {
        await vi.advanceTimersByTimeAsync(45000);
        ws2.simulateMessage({ op: QQ_WS_OP_CODES.HEARTBEAT_ACK });
      }

      expect(MockWebSocket.instances).toHaveLength(2);
      expect(ws2.readyState).toBe(MockWebSocket.OPEN);
      expect(log.mock.calls.filter((call) => String(call[0]).includes('ACK missed'))).toHaveLength(
        0,
      );
    });

    it('should log a missing ACK once and stop the heartbeat instead of looping', async () => {
      const log = vi.fn();
      const api = createMockApi();
      const conn = new QQGatewayConnection(api, {
        log,
        webhookUrl: 'http://localhost:3000/api/agent/webhooks/qq/test_app',
      });

      const connectPromise = conn.connect();
      await vi.advanceTimersByTimeAsync(10);

      const ws = MockWebSocket.instances[0];
      ws.simulateMessage({ op: QQ_WS_OP_CODES.HELLO, d: { heartbeat_interval: 45000 } });
      ws.simulateMessage(createReadyPayload());
      await connectPromise;

      // Never answer with HEARTBEAT_ACK.
      await vi.advanceTimersByTimeAsync(300_000);

      expect(log.mock.calls.filter((call) => String(call[0]).includes('ACK missed'))).toHaveLength(
        1,
      );
    });
  });

  describe('dispatch event forwarding', () => {
    it('should forward message events to webhook URL', async () => {
      const { connectPromise, ws } = await connectAndGetWs();

      ws.simulateMessage({ op: QQ_WS_OP_CODES.HELLO, d: { heartbeat_interval: 45000 } });
      await vi.advanceTimersByTimeAsync(10);

      ws.simulateMessage(createReadyPayload());
      await connectPromise;

      // Simulate a message event
      ws.simulateMessage({
        d: {
          author: { id: 'user_1' },
          content: 'hello',
          group_openid: 'group_1',
          id: 'msg_1',
          timestamp: '2024-01-01T00:00:00Z',
        },
        op: QQ_WS_OP_CODES.DISPATCH,
        s: 2,
        t: 'GROUP_AT_MESSAGE_CREATE',
      });

      await vi.advanceTimersByTimeAsync(10);

      expect(fetch).toHaveBeenCalledWith(
        'http://localhost:3000/api/agent/webhooks/qq/test_app',
        expect.objectContaining({
          body: expect.any(String),
          headers: expect.objectContaining({ 'Content-Type': 'application/json' }),
          method: 'POST',
        }),
      );

      const fetchCall = vi.mocked(fetch).mock.calls[0];
      const forwarded = fetchCall[1]!;
      expect(
        verifyWebhookRequest(
          new Headers(forwarded.headers),
          Buffer.from(String(forwarded.body)),
          'secret',
        ),
      ).toBe(true);
      const body = JSON.parse(forwarded.body as string);
      expect(body.op).toBe(0);
      expect(body.t).toBe('GROUP_AT_MESSAGE_CREATE');
      expect(body.d.content).toBe('hello');
    });
  });

  describe('reconnection', () => {
    it('should handle server reconnect request (OP 7)', async () => {
      const { connectPromise, ws } = await connectAndGetWs();

      ws.simulateMessage({ op: QQ_WS_OP_CODES.HELLO, d: { heartbeat_interval: 45000 } });
      await vi.advanceTimersByTimeAsync(10);

      ws.simulateMessage(createReadyPayload());
      await connectPromise;

      // Server requests reconnect
      ws.simulateMessage({ op: QQ_WS_OP_CODES.RECONNECT });

      // WebSocket should be closed
      expect(ws.readyState).toBe(MockWebSocket.CLOSED);
    });

    it('should handle invalid session (OP 9) with canResume=false', async () => {
      const { connectPromise, ws } = await connectAndGetWs();

      ws.simulateMessage({ op: QQ_WS_OP_CODES.HELLO, d: { heartbeat_interval: 45000 } });
      await vi.advanceTimersByTimeAsync(10);

      ws.simulateMessage(createReadyPayload());
      await connectPromise;

      // Invalid session, cannot resume
      ws.simulateMessage({ d: false, op: QQ_WS_OP_CODES.INVALID_SESSION });
      expect(ws.readyState).toBe(MockWebSocket.CLOSED);
    });

    it('should reconnect after a post-READY close', async () => {
      const { connectPromise, ws } = await connectAndGetWs();

      ws.simulateMessage({ op: QQ_WS_OP_CODES.HELLO, d: { heartbeat_interval: 45000 } });
      await vi.advanceTimersByTimeAsync(10);

      ws.simulateMessage(createReadyPayload());
      await connectPromise;

      ws.close(4000, 'network reset');
      await vi.advanceTimersByTimeAsync(1000);

      expect(MockWebSocket.instances).toHaveLength(2);
    });
  });

  describe('close', () => {
    it('should clean up on close()', async () => {
      const { conn, connectPromise, ws } = await connectAndGetWs();

      ws.simulateMessage({ op: QQ_WS_OP_CODES.HELLO, d: { heartbeat_interval: 45000 } });
      await vi.advanceTimersByTimeAsync(10);

      ws.simulateMessage(createReadyPayload());
      await connectPromise;

      conn.close();
      expect(ws.readyState).toBe(MockWebSocket.CLOSED);
    });

    it('should stop on abort signal', async () => {
      const abort = new AbortController();
      const { connectPromise, ws } = await connectAndGetWs({ abortSignal: abort.signal });

      ws.simulateMessage({ op: QQ_WS_OP_CODES.HELLO, d: { heartbeat_interval: 45000 } });
      await vi.advanceTimersByTimeAsync(10);

      ws.simulateMessage(createReadyPayload());
      await connectPromise;

      abort.abort();
      expect(ws.readyState).toBe(MockWebSocket.CLOSED);
    });
  });

  describe('stale sockets', () => {
    it('reports the failure of the socket that failed, not the one that replaced it', async () => {
      const { api, conn } = createConnection();
      const token = { reject: undefined as unknown as (error: Error) => void };
      const pendingToken = new Promise<string>((_resolve, reject) => {
        token.reject = reject;
      });
      vi.mocked(api.getAccessToken).mockReturnValueOnce(pendingToken);

      type OpenConnection = (url: string, isResume: boolean) => Promise<void>;
      const open = (conn as unknown as { openConnection: OpenConnection }).openConnection.bind(
        conn,
      );

      const firstConnection = open('wss://gateway-a', false);
      firstConnection.catch(() => {});
      await vi.advanceTimersByTimeAsync(10);

      const staleSocket = MockWebSocket.instances[0];
      // A real socket reports its close on a later task, which is the window in which a newer
      // socket can start and reset per-instance state.
      staleSocket.close = (code?: number, reason?: string) => {
        staleSocket.readyState = MockWebSocket.CLOSED;
        setTimeout(() => {
          staleSocket.emit('close', { code: code ?? 1000, reason: reason ?? '' });
        }, 0);
      };
      staleSocket.simulateMessage({ d: { heartbeat_interval: 45000 }, op: QQ_WS_OP_CODES.HELLO });

      token.reject(new Error('token unavailable'));
      // Let identify's rejection handler record the failure and request the close; the close event
      // itself is still pending when the next socket opens.
      for (let tick = 0; tick < 4; tick++) await Promise.resolve();

      const secondConnection = open('wss://gateway-b', false);
      secondConnection.catch(() => {});
      await vi.advanceTimersByTimeAsync(10);

      await expect(firstConnection).rejects.toThrow('token unavailable');
    });
  });

  describe('sequence tracking', () => {
    it('should track sequence numbers from dispatch events', async () => {
      const { connectPromise, ws } = await connectAndGetWs();

      ws.simulateMessage({ op: QQ_WS_OP_CODES.HELLO, d: { heartbeat_interval: 45000 } });
      await vi.advanceTimersByTimeAsync(10);

      ws.simulateMessage(createReadyPayload());
      await connectPromise;

      // Send another event with s=5
      ws.simulateMessage({
        d: { content: 'test' },
        op: QQ_WS_OP_CODES.DISPATCH,
        s: 5,
        t: 'GROUP_AT_MESSAGE_CREATE',
      });

      // Advance to trigger heartbeat
      await vi.advanceTimersByTimeAsync(50000);

      const heartbeats = ws.sentMessages
        .map((m) => JSON.parse(m))
        .filter((p) => p.op === QQ_WS_OP_CODES.HEARTBEAT);

      // Latest heartbeat should use seq=5
      const lastHeartbeat = heartbeats.at(-1);
      expect(lastHeartbeat?.d).toBe(5);
    });
  });
});
