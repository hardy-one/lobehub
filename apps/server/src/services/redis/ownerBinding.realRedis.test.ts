// @vitest-environment node
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import type { ownerBinding as OwnerBindingDomain } from './ownerBinding';

/**
 * Runs the owner-binding Redis domain against a real Redis, so the claim script's counters are
 * exercised as Lua rather than as mocks. Skipped unless `OWNER_BINDING_REAL_REDIS_URL` points at a
 * disposable instance:
 *
 *   docker run -d -p 127.0.0.1:6391:6379 redis:7-alpine
 *   OWNER_BINDING_REAL_REDIS_URL=redis://127.0.0.1:6391 \
 *     vitest run apps/server/src/services/redis/ownerBinding.realRedis.test.ts
 */
const url = process.env.OWNER_BINDING_REAL_REDIS_URL;
const PREFIX = 'qq-app';
const PLATFORM = 'qq';
const CODE = 'ABCD2345';

describe.skipIf(!url)('ownerBinding redis domain (real Redis)', () => {
  const keyPrefix = `ownerbinding-test-${Date.now()}`;
  let domain: typeof OwnerBindingDomain;
  let cleanup: () => Promise<void>;

  beforeAll(async () => {
    vi.resetModules();
    process.env.REDIS_URL = url;
    process.env.REDIS_PREFIX = keyPrefix;
    domain = (await import('./ownerBinding')).ownerBinding;
    const { default: IORedis } = await import('ioredis');
    const raw = new IORedis(url!);
    cleanup = async () => {
      const keys = await raw.keys(`${keyPrefix}:*`);
      if (keys.length > 0) await raw.del(...keys);
      raw.disconnect();
    };
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  afterAll(async () => {
    await cleanup?.();
  });

  it('stops a sender that spent its attempts, without touching another sender', async () => {
    await domain.issue(PLATFORM, PREFIX, CODE);

    for (let attempt = 0; attempt < 5; attempt++) {
      await expect(domain.claim(PLATFORM, PREFIX, 'WRONG', 'sender-a')).resolves.toBe('invalid');
    }

    await expect(domain.claim(PLATFORM, PREFIX, 'WRONG', 'sender-a')).resolves.toBe('throttled');
    // The correct code is refused too: the ceiling is about attempts, not about being wrong.
    await expect(domain.claim(PLATFORM, PREFIX, CODE, 'sender-a')).resolves.toBe('throttled');
    await expect(domain.claim(PLATFORM, PREFIX, CODE, 'sender-b')).resolves.toBe('claimed');
  });

  it('throttles the whole bot once the global window is spent', async () => {
    await domain.issue(PLATFORM, PREFIX, CODE);

    for (let attempt = 0; attempt < 20; attempt++) {
      await expect(domain.claim(PLATFORM, PREFIX, 'WRONG', `stranger-${attempt}`)).resolves.toBe(
        'invalid',
      );
    }

    await expect(domain.claim(PLATFORM, PREFIX, CODE, 'owner')).resolves.toBe('throttled');
  });

  it('lets the global window expire, so the owner may try again', async () => {
    await domain.issue(PLATFORM, PREFIX, CODE);
    vi.useFakeTimers({ toFake: ['Date'] });
    vi.setSystemTime(new Date());

    for (let attempt = 0; attempt < 20; attempt++) {
      await domain.claim(PLATFORM, PREFIX, 'WRONG', `stranger-${attempt}`);
    }
    await expect(domain.claim(PLATFORM, PREFIX, CODE, 'owner')).resolves.toBe('throttled');

    vi.setSystemTime(new Date(Date.now() + 61_000));
    await expect(domain.claim(PLATFORM, PREFIX, CODE, 'owner')).resolves.toBe('claimed');
  });

  it('starts a freshly issued code with clean counters', async () => {
    await domain.issue(PLATFORM, PREFIX, CODE);
    for (let attempt = 0; attempt < 5; attempt++) {
      await domain.claim(PLATFORM, PREFIX, 'WRONG', 'sender-a');
    }
    await expect(domain.claim(PLATFORM, PREFIX, CODE, 'sender-a')).resolves.toBe('throttled');

    // The operator re-issues because the sender is locked out.
    await domain.issue(PLATFORM, PREFIX, 'WXYZ9876');
    await expect(domain.claim(PLATFORM, PREFIX, 'WXYZ9876', 'sender-a')).resolves.toBe('claimed');
  });

  it('forgets the sender counters once the code is claimed', async () => {
    await domain.issue(PLATFORM, PREFIX, CODE);
    for (let attempt = 0; attempt < 4; attempt++) {
      await domain.claim(PLATFORM, PREFIX, 'WRONG', 'sender-a');
    }
    await expect(domain.claim(PLATFORM, PREFIX, CODE, 'sender-a')).resolves.toBe('claimed');

    // Still claimed by the same sender, and no longer guessable after release.
    await domain.release(PLATFORM, PREFIX, CODE);
    await expect(domain.claim(PLATFORM, PREFIX, 'WRONG', 'sender-a')).resolves.toBe('invalid');
    await expect(domain.claim(PLATFORM, PREFIX, 'WRONG', 'sender-a')).resolves.toBe('invalid');
  });
});
