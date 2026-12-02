import { describe, expect, it } from 'vitest';

import type { Message, PipelineContext } from '../../types';
import { TimeReminderInjector } from '../TimeReminderInjector';

const BASE = Date.parse('2026-11-19T20:00:00Z');
const MIN = 60 * 1000;

const makeContext = (messages: Message[]): PipelineContext => ({
  initialState: {
    messages: [],
    model: 'test-model',
    provider: 'test-provider',
  },
  isAborted: false,
  messages,
  metadata: {
    maxTokens: 4000,
    model: 'test-model',
  },
});

const messageAt = (i: number, createdAt: number | string): Message => ({
  content: `user ${i}`,
  createdAt,
  role: 'user',
});

// Extract the text of every current_time_reminder block from the processed messages.
const reminderTexts = (messages: Message[]): string[] => {
  const out: string[] = [];
  for (const m of messages) {
    if (typeof m.content !== 'string') continue;
    for (const match of m.content.matchAll(/It is ([^<]+)\./g)) out.push(match[1]);
  }
  return out;
};

const run = (messages: Message[], config: Record<string, unknown> = {}) =>
  new TimeReminderInjector({ enabled: true, timezone: 'UTC', ...config }).process(
    makeContext(messages),
  );

describe('TimeReminderInjector', () => {
  it('stamps the current turn with a bare block, no SYSTEM CONTEXT wrapper', async () => {
    const result = await run([messageAt(0, BASE)]);

    const content = String(result.messages[0].content);
    expect(content).toBe(
      '<current_time_reminder>\nIt is Thu 2026-11-19 20:00:00 +00:00 (UTC).\n</current_time_reminder>\n\nuser 0',
    );
    expect(content).not.toContain('SYSTEM CONTEXT');
    expect(content).not.toContain('context.instruction');
  });

  it('prepends into the first text part of multimodal content', async () => {
    const message: Message = {
      content: [
        { text: 'describe this', type: 'text' },
        { image_url: { url: 'image' }, type: 'image_url' },
      ],
      createdAt: BASE,
      role: 'user',
    };
    const result = await run([message]);

    const parts = result.messages[0].content as any[];
    expect(parts[0].text).toContain('<current_time_reminder>');
    expect(parts[0].text).toContain('user'.length ? 'describe this' : '');
    expect(parts[1].type).toBe('image_url');
  });

  it('leaves earlier turns byte-identical — the replay snapshot owns them', async () => {
    // Historical turns must never be rewritten here: the context-replay
    // coordinator captured their reminder once and replays it verbatim.
    // Re-stamping them would add a second copy on every later invocation.
    const messages = [messageAt(0, BASE), messageAt(1, BASE + 35 * MIN)];
    const result = await run(messages);

    expect(result.messages[0].content).toBe('user 0');
    expect(String(result.messages[1].content)).toContain('<current_time_reminder>');
    expect(reminderTexts(result.messages)).toEqual(['Thu 2026-11-19 20:35:00 +00:00 (UTC)']);
  });

  it('reminds again only when the next turn is at least the interval later', async () => {
    const close = await run([messageAt(0, BASE), messageAt(1, BASE + 9 * MIN)]);
    expect(reminderTexts(close.messages)).toEqual([]);

    const sparse = await run([messageAt(0, BASE), messageAt(1, BASE + 10 * MIN)]);
    expect(reminderTexts(sparse.messages)).toEqual(['Thu 2026-11-19 20:10:00 +00:00 (UTC)']);
  });

  it('honours a custom interval', async () => {
    const result = await run([messageAt(0, BASE), messageAt(1, BASE + 3 * MIN)], {
      intervalMs: 2 * MIN,
    });
    expect(reminderTexts(result.messages)).toEqual(['Thu 2026-11-19 20:03:00 +00:00 (UTC)']);
  });

  it('ignores synthetic carriers and stamps the last real turn', async () => {
    // BaseFirstUserContentProvider carriers are role=user with createdAt=now and
    // sit ahead of the real history; virtualLastUser and agent-mention-delegation
    // carriers sit at the tail. None of them is a turn the model should be told
    // the time of.
    const head: Message = {
      content: '<user_memory>...</user_memory>',
      createdAt: BASE + 200 * MIN,
      meta: { systemInjection: true },
      role: 'user',
    };
    const tail: Message = {
      content: 'virtual tail',
      createdAt: BASE + 300 * MIN,
      meta: { virtualLastUser: true },
      role: 'user',
    };
    const mention: Message = {
      content: '<mentioned_agents>...delegate...</mentioned_agents>',
      createdAt: BASE + 400 * MIN,
      meta: { injectType: 'agent-mention-delegation' },
      role: 'user',
    };
    const result = await run([
      head,
      messageAt(0, BASE),
      { content: 'assistant', createdAt: BASE + MIN, role: 'assistant' },
      messageAt(1, BASE + 35 * MIN),
      tail,
      mention,
    ]);

    for (const index of [0, 4, 5]) {
      expect(String(result.messages[index].content)).not.toContain('<current_time_reminder>');
    }
    expect(result.messages[1].content).toBe('user 0');
    expect(reminderTexts(result.messages)).toEqual(['Thu 2026-11-19 20:35:00 +00:00 (UTC)']);
  });

  it('does not stamp a turn that already carries the block', async () => {
    const stamped: Message = {
      content:
        '<current_time_reminder>\nIt is Thu 2026-11-19 20:00:00 +00:00 (UTC).\n</current_time_reminder>\n\nuser 0',
      createdAt: BASE,
      role: 'user',
    };
    const result = await run([stamped]);
    expect(result.messages[0].content).toBe(stamped.content);
    expect(reminderTexts(result.messages)).toHaveLength(1);
  });

  it('normalizes epoch number and ISO string createdAt, and survives an invalid timezone', async () => {
    const messages: Message[] = [
      { content: 'number', createdAt: BASE, role: 'user' },
      { content: 'iso', createdAt: new Date(BASE + 40 * MIN).toISOString(), role: 'user' },
    ];

    const result = await run(messages, { timezone: 'Asia/Shanghai' });
    expect(reminderTexts(result.messages)).toEqual([
      // 20:40Z -> 04:40 next day in Shanghai
      'Fri 2026-11-20 04:40:00 +08:00 (Asia/Shanghai)',
    ]);

    // Invalid timezone: no injection, no throw (pipeline must survive).
    const bad = await run(messages, { timezone: 'Not/AZone' });
    expect(reminderTexts(bad.messages)).toEqual([]);
  });

  it('does nothing when disabled', async () => {
    const result = await new TimeReminderInjector({
      enabled: false,
      timezone: 'UTC',
    }).process(makeContext([messageAt(0, BASE)]));
    expect(result.messages[0].content).toBe('user 0');
  });
});
