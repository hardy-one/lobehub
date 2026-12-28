// @vitest-environment node
import { type SQL, sql } from 'drizzle-orm';
import { describe, expect, it, vi } from 'vitest';

import { topics } from '../../schemas';
import { listTopicsForAutoMemory, listTopicsForMemoryExtractor } from './memoryExtractor';

type WhereCapture = { where?: SQL };

const createContext = (capture: WhereCapture) =>
  ({
    db: {
      query: {
        topics: {
          findMany: vi.fn((args: WhereCapture) => {
            capture.where = args.where;
            return Promise.resolve([]);
          }),
        },
      },
    },
    notShareVisitor: () => undefined,
    ownership: () => undefined,
    userId: 'user-1',
  }) as never;

/** Render the captured Drizzle condition to parameterized SQL without a live DB. */
const renderWhere = (where: SQL | undefined) => {
  const params: unknown[] = [];
  const sql = where?.toQuery({
    casing: { getColumnCasing: (column: any) => column.name } as never,
    escapeName: (name: string) => `"${name}"`,
    escapeParam: (_, value: unknown) => {
      params.push(value);
      return `$${params.length}`;
    },
    escapeString: (value: string) => `'${value.replaceAll("'", "''")}'`,
  });
  return { params, sql: sql?.sql ?? '' };
};

describe('listTopicsForMemoryExtractor agent_signal exclusion', () => {
  it('excludes agent_signal without dropping NULL-trigger normal chats', async () => {
    const capture: WhereCapture = {};
    await listTopicsForMemoryExtractor(createContext(capture));

    const { params, sql } = renderWhere(capture.where);
    expect(sql).toContain('"trigger"');
    expect(params).toContain('agent_signal');
    // NULL-safe: `IS NULL` branch must be present, and never a bare `<> 'agent_signal'`.
    expect(sql.toLowerCase()).toMatch(/is null/);
    expect(sql.toLowerCase()).toMatch(/\(.*"trigger".*is null.*"trigger".*<> \$/);
    // Bare `ne(trigger, 'agent_signal')` would be `and ... "trigger" <> $N` without `IS NULL`
    // in the same parenthesized group; ensure the exclusion sits inside a NULL-safe group.
    expect(sql).not.toMatch(/and\s+"topics"\."trigger"\s*<>\s*\$/);
  });

  it('keeps listTopicsForAutoMemory restricted to NULL or chat triggers', async () => {
    const selectChain = {
      from: vi.fn().mockReturnThis(),
      innerJoin: vi.fn().mockReturnThis(),
      where: vi.fn().mockReturnThis(),
      groupBy: vi.fn().mockReturnThis(),
      having: vi.fn().mockReturnThis(),
      orderBy: vi.fn().mockResolvedValue([]),
    };
    const ctx = {
      db: { select: vi.fn(() => selectChain) },
      ownership: () => undefined,
      userId: 'user-1',
    } as never;

    await listTopicsForAutoMemory(ctx, {
      activeAfter: new Date('2026-01-01T00:00:00Z'),
      idleBefore: new Date('2026-01-02T00:00:00Z'),
      limit: 10,
      minUserMessages: 1,
    });

    const { params, sql } = renderWhere(selectChain.where.mock.calls[0][0]);
    expect(sql).toContain('"trigger"');
    expect(params).toContain('chat');
    expect(params).not.toContain('agent_signal');
    expect(sql.toLowerCase()).toMatch(/is null/);
  });

  it('NULL-safe condition is required: bare <> drops NULL trigger rows', () => {
    // SQL three-valued logic: NULL <> 'agent_signal' evaluates to NULL (false in WHERE),
    // so a bare ne() would drop normal topics whose trigger IS NULL.
    const bareNe = renderWhere(sql`${topics.trigger} <> ${'agent_signal'}`);
    expect(bareNe.sql).toMatch(/"trigger"\s*<>\s*\$/);
    expect(bareNe.sql.toLowerCase()).not.toMatch(/is null/);

    const nullSafe = renderWhere(
      sql`(${topics.trigger} IS NULL OR ${topics.trigger} <> ${'agent_signal'})`,
    );
    expect(nullSafe.sql.toLowerCase()).toMatch(/is null/);
    expect(nullSafe.params).toContain('agent_signal');
  });
});
