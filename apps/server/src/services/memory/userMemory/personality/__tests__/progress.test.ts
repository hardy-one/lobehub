import { describe, expect, it } from 'vitest';

import { isCursorAfter } from '../progress';

const cursor = (cursorAt: string, cursorId: string) => ({ cursorAt, cursorId, lastRunAt: null });

describe('isCursorAfter', () => {
  it('uses microseconds before cursorId when timestamps are in the same millisecond', () => {
    const later = cursor('2026-01-15T20:00:02.123900Z', 'a');
    const earlier = cursor('2026-01-15T20:00:02.123100Z', 'z');

    expect(isCursorAfter(later, earlier)).toBe(true);
    expect(isCursorAfter(earlier, later)).toBe(false);
  });

  it('uses cursorId only when timestamps represent the same instant at microsecond precision', () => {
    const higherId = cursor('2026-01-15T20:00:02.123Z', 'z');
    const lowerId = cursor('2026-01-15T20:00:02.123000Z', 'a');

    expect(isCursorAfter(higherId, lowerId)).toBe(true);
    expect(isCursorAfter(lowerId, higherId)).toBe(false);
    expect(isCursorAfter(lowerId, lowerId)).toBe(false);
  });

  it('compares timezone-qualified timestamps at the same absolute microsecond precision', () => {
    const later = cursor('2026-01-16T04:00:02.123456+08:00', 'a');
    const earlier = cursor('2026-01-15T20:00:02.123455Z', 'z');
    const sameInstant = cursor('2026-01-15T20:00:02.123456Z', 'a');

    expect(isCursorAfter(later, earlier)).toBe(true);
    expect(isCursorAfter(later, sameInstant)).toBe(false);
    expect(isCursorAfter(sameInstant, later)).toBe(false);
  });
});
