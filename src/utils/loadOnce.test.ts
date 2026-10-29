import { describe, expect, it, vi } from 'vitest';

import { loadOnce } from './loadOnce';

describe('loadOnce', () => {
  it('runs the loader once and shares its promise', async () => {
    const load = vi.fn(async () => 'loaded');
    const once = loadOnce(load);

    const first = once();
    expect(once()).toBe(first);
    await expect(first).resolves.toBeUndefined();
    expect(load).toHaveBeenCalledTimes(1);
  });

  it('forgets a rejected attempt so a later caller retries', async () => {
    const load = vi
      .fn()
      .mockRejectedValueOnce(new Error('chunk unavailable'))
      .mockResolvedValueOnce('loaded');
    const once = loadOnce(load);

    await expect(once()).rejects.toThrow('chunk unavailable');
    await expect(once()).resolves.toBeUndefined();
    expect(load).toHaveBeenCalledTimes(2);
  });
});
