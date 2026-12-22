import { describe, expect, it } from 'vitest';

import { compressContextSystemPrompt } from '../../prompts';
import { chainCompressContext } from '../compressContext';

const history = '[User]\nRename the CLI flag to --dry\n[Assistant]\nRenamed in src/cli.ts';

const userContent = (result: ReturnType<typeof chainCompressContext>) =>
  result.messages![1].content as string;

describe('chainCompressContext', () => {
  it('keeps the system prompt static across first compressions, updates and kept tails', () => {
    const variants = [
      chainCompressContext(history),
      chainCompressContext(history, 'Earlier summary'),
      chainCompressContext(history, 'Earlier summary', { hasKeptRecentHistory: true }),
    ];

    for (const result of variants) {
      expect(result.messages![0]).toEqual({ content: compressContextSystemPrompt, role: 'system' });
    }
  });

  it('asks for a fresh snapshot on the first compression', () => {
    const content = userContent(chainCompressContext(history));

    expect(content).not.toContain('<existing_summary>');
    expect(content).toContain(
      '<chat_history>\n[User]\nRename the CLI flag to --dry\n[Assistant]\nRenamed in src/cli.ts\n</chat_history>',
    );
    expect(content).toContain('Write the snapshot of the conversation above.');
    expect(content).not.toContain('word for word right after the snapshot');
  });

  it('asks to update the earlier snapshots, placed before the new history', () => {
    const content = userContent(chainCompressContext(history, 'First\n\nSecond'));

    expect(content.indexOf('<existing_summary>\nFirst\n\nSecond\n</existing_summary>')).toBe(0);
    expect(content.indexOf('</existing_summary>')).toBeLessThan(content.indexOf('<chat_history>'));
    expect(content).toContain('possibly more than one');
    expect(content).toContain('Move work that has since finished to Done');
    expect(content).toContain('Remove decisions, plans and facts the new history reverses');
    expect(content).not.toContain('Write the snapshot of the conversation above.');
  });

  it('uses the deterministic tool rule and keeps an empty history tagged', () => {
    const result = chainCompressContext('', 'Earlier summary');

    expect(result.messages![0].content).not.toContain('`<tool_call>`');
    expect(result.messages![0].content).toContain('arguments and outputs may be cut short');
    expect(userContent(result)).toContain('<chat_history>\n\n</chat_history>');
  });

  it('treats a blank earlier summary as a first compression', () => {
    expect(userContent(chainCompressContext(history, '  '))).not.toContain('<existing_summary>');
  });

  it('mentions the verbatim recent messages only when they exist', () => {
    expect(
      userContent(chainCompressContext(history, undefined, { hasKeptRecentHistory: true })),
    ).toContain('word for word right after the snapshot');
    expect(
      userContent(chainCompressContext(history, undefined, { hasKeptRecentHistory: false })),
    ).not.toContain('word for word right after the snapshot');
  });
});

describe('compressContextSystemPrompt', () => {
  it('asks for a sectioned, third-person hand-off snapshot', () => {
    for (const heading of [
      '### Goal',
      '### User Constraints & Preferences',
      '### Key Facts & Decisions',
      '### Progress',
      '### Errors & Fixes',
      '### Next Step',
    ])
      expect(compressContextSystemPrompt).toContain(heading);
    expect(compressContextSystemPrompt).toContain('neutral third person');
    expect(compressContextSystemPrompt).toContain('record only what they confirm');
  });
});
