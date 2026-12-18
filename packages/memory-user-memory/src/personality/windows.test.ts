import { describe, expect, it } from 'vitest';

import {
  buildPersonalityWindows,
  buildWindowId,
  formatPersonalityWindowMaterial,
  type PersonalityMaterialMessage,
} from './windows';

const message = (index: number, overrides: Partial<PersonalityMaterialMessage> = {}) => ({
  content: `message ${index}`,
  createdAt: new Date(Date.UTC(2026, 11, 6, 8, 0, index)),
  id: `msg_${String(index).padStart(3, '0')}`,
  role: 'user' as const,
  sourceId: 'topic_a',
  ...overrides,
});

describe('personality windows', () => {
  it('cuts a round into windows that cover every message once', () => {
    const messages = Array.from({ length: 45 }, (_, index) =>
      message(index, { sourceId: `topic_${index}` }),
    );
    const windows = buildPersonalityWindows(messages);

    expect(windows.map((item) => item.messages.length)).toEqual([20, 20, 5]);
    expect(windows.flatMap((item) => item.messages.map((entry) => entry.id))).toEqual(
      messages.map((entry) => entry.id),
    );
    expect(windows[0]?.partial).toBe(false);
    expect(windows[2]?.partial).toBe(true);
  });

  it('finishes the topic a window ends in, within the extension bound', () => {
    const messages = Array.from({ length: 12 }, (_, index) => message(index));
    const windows = buildPersonalityWindows(messages, 4);

    // 4 + 5 extension messages all belong to the same topic, so they stay together.
    expect(windows[0]?.messages).toHaveLength(9);
    expect(windows[0]?.extended).toBe(true);
    expect(windows[1]?.messages).toHaveLength(3);
  });

  it('does not extend across a topic boundary', () => {
    const messages = [
      message(0),
      message(1),
      message(2),
      message(3, { sourceId: 'topic_b' }),
      message(4, { sourceId: 'topic_b' }),
    ];
    const windows = buildPersonalityWindows(messages, 3);

    expect(windows[0]?.messages).toHaveLength(3);
    expect(windows[0]?.extended).toBe(false);
    expect(windows[1]?.messages.map((item) => item.id)).toEqual(['msg_003', 'msg_004']);
  });

  it('builds a deterministic window id from the last message', () => {
    const messages = [message(0), message(1)];
    expect(buildWindowId(messages)).toBe('w-202612060800-msg_001');
    expect(buildWindowId(messages)).toBe(buildWindowId(messages));
    expect(() => buildWindowId([])).toThrow(RangeError);
  });

  it('rejects a window size that cannot produce a window', () => {
    expect(() => buildPersonalityWindows([message(0)], 0)).toThrow(RangeError);
  });

  it('renders ids, roles and source ids as citation targets', () => {
    const rendered = formatPersonalityWindowMaterial([
      message(0, { content: 'a <b> & "c"' }),
      message(1, { role: 'assistant' }),
    ]);

    expect(rendered).toContain('<recent_messages count="2">');
    expect(rendered).toContain('id="msg_000"');
    expect(rendered).toContain('role="user"');
    expect(rendered).toContain('source_id="topic_a"');
    expect(rendered).toContain('role="assistant"');
    // Text is escaped; an unescaped attribute would break the block the model reads.
    expect(rendered).toContain('a &lt;b&gt; &amp; "c"');
  });
});
