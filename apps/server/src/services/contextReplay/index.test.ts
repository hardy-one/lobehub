import { expect, it } from 'vitest';

import { redactRevokedSnapshots, revokedContextSources } from './index';

const accessContext = { db: {} as never, userId: 'user' };

it('checks and returns each source once', async () => {
  await expect(
    revokedContextSources(accessContext, ['unknown:x', 'unknown:x', 'unknown:y']),
  ).resolves.toEqual(['unknown:x', 'unknown:y']);
});

it('does not re-deduplicate the source list for every element', async () => {
  const sources = Array.from({ length: 20_000 }, (_, index) => `tool:test-${index}`);
  const startedAt = performance.now();

  await expect(revokedContextSources(accessContext, sources)).resolves.toEqual([]);

  expect(performance.now() - startedAt).toBeLessThan(3000);
}, 60_000);

it('does not return raw private input after a source is revoked', () => {
  const result = redactRevokedSnapshots(
    {
      a1: {
        invocationId: 'a1',
        sessionKey: 'openai:gpt-4',
        version: 1,
        sourceIds: ['document:private'],
        system: [{ role: 'system', content: 'PRIVATE PROMPT' }],
        changes: [
          {
            key: 'memory',
            sourceIds: [],
            messages: [{ id: 'm1', role: 'user', content: 'PRIVATE MEMORY' }],
          },
        ],
      },
    },
    ['document:private'],
  );
  expect(JSON.stringify(result)).not.toContain('PRIVATE');
  expect(result.a1.invalidated).toBe(true);
});
