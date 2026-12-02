import type { UIChatMessage } from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import { MessagesEngine } from '../MessagesEngine';
import type { MessagesEngineParams } from '../types';

const BASE = Date.parse('2026-11-27T00:00:00Z');
const MIN = 60 * 1000;

const user = (id: string, createdAt: number): UIChatMessage =>
  ({ content: id, createdAt, id, role: 'user' }) as UIChatMessage;

const run = (overrides: Partial<MessagesEngineParams> = {}) =>
  new MessagesEngine({
    messages: [user('u1', BASE)],
    model: 'gpt-4',
    provider: 'openai',
    systemRole: 'Test persona',
    timezone: 'UTC',
    ...overrides,
  }).process();

const reminderTexts = (messages: UIChatMessage[]): string[] => {
  const out: string[] = [];
  for (const message of messages) {
    for (const match of String(message.content ?? '').matchAll(/It is ([^<]+)\./g)) {
      out.push(match[1]);
    }
  }
  return out;
};

describe('deterministic time reminders in the messages engine', () => {
  it('keeps reminder counts stable over three consecutive builds', async () => {
    const offsets = [0, 9, 35];
    const messages = offsets.flatMap((offset, index) => [
      user(`u${index}`, BASE + offset * MIN),
      {
        content: `a${index}`,
        createdAt: BASE + offset * MIN + 1000,
        id: `a${index}`,
        role: 'assistant',
      } as UIChatMessage,
    ]);
    messages.pop();

    const runs: string[][] = [];
    for (let build = 1; build <= 3; build++) {
      const result = await run({
        contextReplay: { invocationId: `build-${build}` },
        messages,
      });
      runs.push(reminderTexts(result.messages));
    }

    const expected = [
      'Fri 2026-11-27 00:00:00 +00:00 (UTC)',
      'Fri 2026-11-27 00:35:00 +00:00 (UTC)',
    ];
    expect(runs).toEqual([expected, expected, expected]);
  });
});
