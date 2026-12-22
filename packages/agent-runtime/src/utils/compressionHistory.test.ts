import { countContextTokens } from '@lobechat/context-engine';
import type { UIChatMessage } from '@lobechat/types';
import { describe, expect, it } from 'vitest';

import {
  buildDeterministicHistory,
  estimateHistoryTokens,
  getDeterministicHistoryBudget,
  splitDeterministicHistory,
} from './compressionHistory';

const message = (value: Record<string, unknown>) => value as unknown as UIChatMessage;

describe('buildDeterministicHistory', () => {
  it('keeps user and assistant text, drops reasoning and compresses tool calls and results', () => {
    const history = buildDeterministicHistory({
      messages: [
        message({ content: 'fix the parser', id: 'u1', reasoning: 'hidden chain', role: 'user' }),
        message({
          content: 'I will inspect the file.',
          id: 'a1',
          reasoning: 'secret reasoning',
          role: 'assistant',
          tools: [
            {
              apiName: 'readFile',
              arguments: '{"path":"src/parser.ts","loc":[1,80]}',
              id: 'call-1',
              identifier: 'fs',
            },
          ],
        }),
        message({
          content: 'line 1\nline 2',
          id: 't1',
          plugin: { apiName: 'readFile', identifier: 'fs' },
          role: 'tool',
          tool_call_id: 'call-1',
        }),
      ],
    });

    expect(history.text).toBe(
      [
        '[User]\nfix the parser',
        '[Assistant]\nI will inspect the file.',
        '[Tool] fs.readFile(path="src/parser.ts", loc=[1, 80]) → [ok] line 1 line 2',
      ].join('\n'),
    );
    expect(history.text).not.toContain('reasoning');
  });

  it('omits large write payloads and keeps command and path arguments', () => {
    const history = buildDeterministicHistory({
      messages: [
        message({
          content: '',
          id: 'a1',
          role: 'assistant',
          tools: [
            {
              apiName: 'writeFile',
              arguments: JSON.stringify({ content: 'x'.repeat(5000), path: 'src/a.ts' }),
              id: 'call-1',
              identifier: 'fs',
            },
            {
              apiName: 'runCommand',
              arguments: JSON.stringify({ command: 'bun test', cwd: '/repo' }),
              id: 'call-2',
              identifier: 'shell',
            },
          ],
        }),
        message({
          content: 'all tests passed',
          id: 't1',
          plugin: { apiName: 'writeFile', identifier: 'fs' },
          role: 'tool',
          tool_call_id: 'call-1',
        }),
        message({
          content: 'AssertionError: expected 1 to be 2',
          id: 't2',
          plugin: { apiName: 'runCommand', identifier: 'shell' },
          role: 'tool',
          tool_call_id: 'call-2',
        }),
      ],
    });

    expect(history.text).toContain('[Tool] fs.writeFile(path="src/a.ts") → [ok] all tests passed');
    expect(history.text).toContain(
      '[Tool] shell.runCommand(cwd="/repo", command="bun test") → [error] AssertionError: expected 1 to be 2',
    );
    expect(history.text).not.toContain('xxxx');
  });

  it('marks plugin errors as errors and prefers their message', () => {
    const history = buildDeterministicHistory({
      messages: [
        message({
          content: '',
          id: 'a1',
          role: 'assistant',
          tools: [{ apiName: 'editFile', arguments: '{}', id: 'call-1', identifier: 'fs' }],
        }),
        message({
          content: 'some output',
          id: 't1',
          plugin: { apiName: 'editFile', identifier: 'fs' },
          pluginError: { message: 'old_string not found in src/a.ts' },
          role: 'tool',
          tool_call_id: 'call-1',
        }),
      ],
    });

    expect(history.text).toContain('[error] old_string not found in src/a.ts');
  });

  it('keeps non-standard roles with content and skips system and empty messages', () => {
    const history = buildDeterministicHistory({
      messages: [
        message({ content: 'system prompt', id: 's1', role: 'system' }),
        message({ content: 'task callback payload', id: 'cb1', role: 'taskCallback' }),
        message({ content: '', id: 'v1', role: 'verify' }),
        message({ content: 'next task', id: 'u1', role: 'user' }),
      ],
    });

    expect(history.text).toBe('[Role: taskCallback]\ntask callback payload\n[User]\nnext task');
  });

  it('does not reuse a tool call already paired by call id', () => {
    const history = buildDeterministicHistory({
      messages: [
        message({
          content: '',
          id: 'a1',
          role: 'assistant',
          tools: [
            { apiName: 'readFile', arguments: '{"path":"a.ts"}', id: 'call-1', identifier: 'fs' },
            { apiName: 'readFile', arguments: '{"path":"b.ts"}', id: 'call-2', identifier: 'fs' },
          ],
        }),
        message({
          content: 'a content',
          id: 't1',
          plugin: { apiName: 'readFile', identifier: 'fs' },
          role: 'tool',
          tool_call_id: 'call-1',
        }),
        message({
          content: 'duplicate result',
          id: 't3',
          plugin: { apiName: 'readFile', identifier: 'fs' },
          role: 'tool',
          tool_call_id: 'call-1',
        }),
        message({
          content: 'b content',
          id: 't2',
          plugin: { apiName: 'readFile', identifier: 'fs' },
          role: 'tool',
          tool_call_id: 'call-2',
        }),
      ],
    });

    expect(history.text).toContain(
      '[Tool] fs.readFile(path="a.ts") → [ok] a content',
    );
    expect(history.text).toContain(
      '[Tool] fs.readFile(path="b.ts") → [ok] b content',
    );
    expect(history.text).toContain('[Tool] fs.readFile → [ok] duplicate result');
  });



  it('keeps the newest whole blocks within the recent budget', () => {
    const history = buildDeterministicHistory({
      messages: Array.from({ length: 5 }, (_, index) =>
        message({ content: `message ${index} ` + 'word '.repeat(200), id: `u${index}`, role: 'user' }),
      ),
    });
    const split = splitDeterministicHistory(history, 1000);

    expect(split.recent.length).toBeGreaterThan(0);
    expect(split.older.length).toBeGreaterThan(0);
    expect(split.recent.at(-1)!.text).toContain('message 4');
  });


  it('labels compressed groups as summaries', () => {
    const history = buildDeterministicHistory({
      messages: [message({ content: 'older snapshot', id: 'c1', role: 'compressedGroup' })],
    });

    expect(history.text).toBe('[Summary]\nolder snapshot');
  });

  it('keeps a block only when it fits the exact recent budget', () => {
    const history = buildDeterministicHistory({
      messages: [
        message({ content: 'older message', id: 'u1', role: 'user' }),
        message({ content: 'newer message', id: 'u2', role: 'user' }),
      ],
    });
    const newest = history.blocks.at(-1)!;

    expect(splitDeterministicHistory(history, newest.tokens).recent).toHaveLength(1);
    expect(splitDeterministicHistory(history, newest.tokens - 1).recent).toHaveLength(0);
  });

  it('uses raw token counts for the deterministic budget', () => {
    const text = 'fix the parser '.repeat(100);
    const counted = countContextTokens({
      messages: [{ content: text, role: 'user' } as UIChatMessage],
    });

    expect(counted.adjustedTotal).toBeGreaterThan(counted.rawTotal);
    expect(estimateHistoryTokens(text)).toBe(counted.rawTotal);
  });

  it('scales deterministic budgets with the model window', () => {
    expect(getDeterministicHistoryBudget({ maxWindowToken: 128_000 })).toEqual({
      maxTokens: 50_000,
      recentTokens: 20_000,
    });
    expect(getDeterministicHistoryBudget({ maxWindowToken: 32_000 })).toEqual({
      maxTokens: 16_000,
      recentTokens: 6400,
    });
    expect(getDeterministicHistoryBudget({ maxWindowToken: 64_000 })).toEqual({
      maxTokens: 32_000,
      recentTokens: 12_800,
    });
  });
});
