import type { StateAdapter } from 'chat';
import { Chat, stringifyMarkdown } from 'chat';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { createQQAdapter } from './adapter';
import { QQApiClient } from './api';
import { QQFormatConverter } from './format-converter';
import { QQ_EVENT_TYPES, QQ_OP_CODES } from './types';

/** Minimal in-memory `StateAdapter`; production wires ioredis. */
const createMemoryState = (): StateAdapter => {
  const values = new Map<string, unknown>();
  const lists = new Map<string, unknown[]>();
  const queues = new Map<string, unknown[]>();
  const subscribed = new Set<string>();

  return {
    acquireLock: async (threadId) => ({ expiresAt: Number.MAX_SAFE_INTEGER, threadId, token: 't' }),
    appendToList: async (key, value) => {
      lists.set(key, [...(lists.get(key) ?? []), value]);
    },
    connect: async () => {},
    delete: async (key) => {
      values.delete(key);
    },
    dequeue: async (threadId) => (queues.get(threadId)?.shift() as any) ?? null,
    disconnect: async () => {},
    enqueue: async (threadId, entry) => {
      const queue = [...(queues.get(threadId) ?? []), entry];
      queues.set(threadId, queue);
      return queue.length;
    },
    extendLock: async () => true,
    forceReleaseLock: async () => {},
    get: async <T>(key: string) => (values.get(key) ?? null) as T | null,
    getList: async <T>(key: string) => (lists.get(key) ?? []) as T[],
    isSubscribed: async (threadId) => subscribed.has(threadId),
    queueDepth: async (threadId) => queues.get(threadId)?.length ?? 0,
    releaseLock: async () => {},
    set: async (key, value) => {
      values.set(key, value);
    },
    setIfNotExists: async (key, value) => {
      if (values.has(key)) return false;
      values.set(key, value);
      return true;
    },
    subscribe: async (threadId) => {
      subscribed.add(threadId);
    },
    unsubscribe: async (threadId) => {
      subscribed.delete(threadId);
    },
  };
};

/** QQ's auth + bot-info endpoints; everything else is never reached in these tests. */
const stubQQHttp = () => {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: any) => {
      const url = String(input);
      const json = { 'content-type': 'application/json' };
      if (url.includes('getAppAccessToken')) {
        return new Response(JSON.stringify({ access_token: 'token', expires_in: 7200 }), {
          headers: json,
          status: 200,
        });
      }
      if (url.endsWith('/users/@me')) {
        return new Response(JSON.stringify({ id: 'BOT_USER_ID', username: 'qq-bot' }), {
          headers: json,
          status: 200,
        });
      }
      return new Response('{}', { headers: json, status: 200 });
    }),
  );
};

const makeRequest = (body: unknown) => {
  const serialized = JSON.stringify(body);

  return new Request('http://localhost/webhook', {
    body: serialized,
    headers: new QQApiClient('app', 'secret').webhookHeaders(serialized),
    method: 'POST',
  });
};

const dispatch = (t: string, d: Record<string, any>) => ({
  d: {
    author: { id: 'user_1' },
    content: '帮我看看这个',
    group_openid: 'group_1',
    id: 'msg_1',
    timestamp: '2026-11-12T10:00:00Z',
    ...d,
  },
  id: 'event_1',
  op: QQ_OP_CODES.DISPATCH,
  t,
});

const waitFor = async (predicate: () => boolean, timeoutMs = 2000) => {
  const startedAt = Date.now();
  while (!predicate()) {
    if (Date.now() - startedAt > timeoutMs) throw new Error('timed out waiting for handler');
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
};

const createChat = async () => {
  stubQQHttp();

  const adapter = createQQAdapter({ appId: 'app', clientSecret: 'secret' });
  const chat = new Chat({
    adapters: { qq: adapter },
    state: createMemoryState(),
    userName: 'qq-bot',
  });
  await chat.initialize();

  return { adapter, chat };
};

describe('QQ full group messages (GROUP_MESSAGE_CREATE)', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('routes an unaddressed group message as chatter instead of a mention', async () => {
    const { adapter, chat } = await createChat();

    const chatter: string[] = [];
    let mentions = 0;
    chat.onNewMessage(/.*/, async (_thread, message) => {
      chatter.push(message.text);
    });
    chat.onNewMention(async () => {
      mentions += 1;
    });

    await adapter.handleWebhook(
      makeRequest(dispatch(QQ_EVENT_TYPES.GROUP_MESSAGE_CREATE, { mentions: [] })),
    );
    await waitFor(() => chatter.length === 1);

    expect(chatter[0]).toBe('帮我看看这个');
    expect(mentions).toBe(0);
  });

  it('keeps a full group message that mentions the bot on the mention path', async () => {
    const { adapter, chat } = await createChat();

    const mentioned: string[] = [];
    let chatter = 0;
    let rawMentions: unknown;
    chat.onNewMessage(/.*/, async () => {
      chatter += 1;
    });
    chat.onNewMention(async (_thread, message) => {
      mentioned.push(message.text);
      rawMentions = (message.raw as { mentions?: unknown })?.mentions;
    });

    // QQ rewrites an @-mention to `<@member_openid>`, which the bot id cannot be matched against,
    // so the payload's `mentions` list is what identifies the bot here.
    await adapter.handleWebhook(
      makeRequest(
        dispatch(QQ_EVENT_TYPES.GROUP_MESSAGE_CREATE, {
          content: '<@B2C3D4E5F6A1B2C3D4E5F60718293A4B> 帮我看下',
          mentions: [{ id: 'BOT_USER_ID' }],
        }),
      ),
    );
    await waitFor(() => mentioned.length === 1);

    expect(mentioned[0]).toBe('帮我看下');
    expect(chatter).toBe(0);
    // Carried through so a consumer can re-derive the mention without the raw event.
    expect(rawMentions).toEqual([{ id: 'BOT_USER_ID' }]);
  });

  it('treats a mentions entry flagged is_you as the bot', async () => {
    const { adapter, chat } = await createChat();

    const mentioned: string[] = [];
    chat.onNewMention(async (_thread, message) => {
      mentioned.push(message.text);
    });

    await adapter.handleWebhook(
      makeRequest(
        dispatch(QQ_EVENT_TYPES.GROUP_MESSAGE_CREATE, {
          content: '帮我看下',
          mentions: [{ is_you: true, scope: 'group' }],
        }),
      ),
    );
    await waitFor(() => mentioned.length === 1);

    expect(mentioned[0]).toBe('帮我看下');
  });
});

describe('QQ sender identity', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  const captureAuthor = async (eventType: string, payload: Record<string, any>) => {
    const { adapter, chat } = await createChat();

    const authors: Array<{ fullName: string; userId: string; userName: string }> = [];
    const collect = async (_thread: unknown, message: { author: any }) => {
      authors.push(message.author);
    };
    chat.onNewMessage(/.*/, collect);
    // A c2c message reaches the DM handler instead of the channel one.
    chat.onDirectMessage(collect);

    await adapter.handleWebhook(makeRequest(dispatch(eventType, payload)));
    await waitFor(() => authors.length === 1);

    return authors[0];
  };

  it('shows the sender nickname in a group instead of the openid', async () => {
    const author = await captureAuthor(QQ_EVENT_TYPES.GROUP_MESSAGE_CREATE, {
      author: { member_openid: 'F6A8B9C0D1E2', username: '小明' },
    });

    expect(author.fullName).toBe('小明');
    expect(author.userName).toBe('小明');
    // The openid stays the identity used for matching and replies.
    expect(author.userId).toBe('F6A8B9C0D1E2');
  });

  it('shows the sender nickname in a direct message too', async () => {
    const author = await captureAuthor(QQ_EVENT_TYPES.C2C_MESSAGE_CREATE, {
      author: { user_openid: 'A1B2C3D4E5F6', username: '小红' },
      group_openid: undefined,
    });

    expect(author.fullName).toBe('小红');
    expect(author.userName).toBe('小红');
    expect(author.userId).toBe('A1B2C3D4E5F6');
  });

  it('falls back to the openid when the payload carries no nickname', async () => {
    const author = await captureAuthor(QQ_EVENT_TYPES.GROUP_MESSAGE_CREATE, {
      author: { member_openid: 'F6A8B9C0D1E2', username: '' },
    });

    expect(author.fullName).toBe('F6A8B9C0D1E2');
    expect(author.userName).toBe('F6A8B9C0D1E2');
  });
});

describe('QQ mention markers', () => {
  const converter = new QQFormatConverter();

  it('strips the address markers QQ produces', () => {
    expect(converter.cleanMentions('<@123> 你好 <@!456>')).toBe('你好');
    // 12 hex characters as `protocol-spec.md` §6.1 shows, 32 as live payloads carry.
    expect(converter.cleanMentions('<@F6A8B9C0D1E2> 你好')).toBe('你好');
    expect(converter.cleanMentions('<@!F6A8B9C0D1E2> 你好')).toBe('你好');
    expect(converter.cleanMentions('<@B2C3D4E5F6A1B2C3D4E5F60718293A4B> 你好')).toBe('你好');
    // A numeric account id, as the guild spec's `<@!11586990140073229091>` example shows.
    expect(converter.cleanMentions('<@!11586990140073229091> 你好')).toBe('你好');
    expect(converter.cleanMentions('<@all> 你好')).toBe('你好');
  });

  it('strips a marker by the id the event reported, whatever its shape', () => {
    expect(converter.cleanMentions('<@B2C3D4E5F6> 你好', ['B2C3D4E5F6'])).toBe('你好');
    expect(converter.cleanMentions('<@!B2C3D4E5F6> 你好', ['B2C3D4E5F6'])).toBe('你好');
  });

  it('leaves text that only looks like a marker untouched', () => {
    expect(converter.cleanMentions('Use <@foo> in the config')).toBe('Use <@foo> in the config');
    // Hex lengths the specs and live payloads do not use stay in the text.
    expect(converter.cleanMentions('Use <@abcdef0123456789> here')).toBe(
      'Use <@abcdef0123456789> here',
    );
  });

  it('cleans the same way on the markdown path', () => {
    expect(stringifyMarkdown(converter.toAst('Use <@foo> here')).trim()).toBe('Use <@foo> here');
    expect(
      stringifyMarkdown(converter.toAst('<@B2C3D4E5F6A1B2C3D4E5F60718293A4B> 你好')).trim(),
    ).toBe('你好');
  });
});
