// @vitest-environment node
import type * as MemoryUserMemoryModule from '@lobechat/memory-user-memory';
import { type MemoryExtractionRuntimeOptions } from '@lobechat/memory-user-memory';
import { eq } from 'drizzle-orm';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { getTestDB } from '@/database/core/getTestDB';
import {
  userPersonalityProfileHistories,
  userPersonalityProfiles,
  users,
} from '@/database/schemas';

import { UserPersonalityExtractionService } from '../service';

const { parseUserPersonalityDocument } =
  await import('../../../../../../../../packages/memory-user-memory/src/schemas/personality');

const configService = await import('@/server/globalConfig/parseMemoryExtractionConfig');

const document = {
  bigFive: {
    aspects: [
      { aspect: 'O-Intellect', confidence: 0.7, score: 0.6 },
      { aspect: 'O-OpennessToExperience', confidence: 0.7, score: 0.6 },
      { aspect: 'C-Orderliness', confidence: 0.7, score: 0.6 },
      { aspect: 'C-Productivity', confidence: 0.7, score: 0.6 },
      { aspect: 'E-Assertiveness', confidence: 0.7, score: 0.6 },
      { aspect: 'E-Enthusiasm', confidence: 0.7, score: 0.6 },
      { aspect: 'A-Compassion', confidence: 0.7, score: 0.6 },
      { aspect: 'A-Politeness', confidence: 0.7, score: 0.6 },
      { aspect: 'N-Emotionality', confidence: 0.7, score: 0.6 },
      { aspect: 'N-Withdrawal', confidence: 0.7, score: 0.6 },
    ],
    domains: ['O', 'C', 'E', 'A', 'N'].map((domain) => ({
      confidence: 0.7,
      domain,
      level: 'high',
      score: 60,
    })),
    facets: ['O', 'C', 'E', 'A', 'N'].flatMap((domain) =>
      [1, 2, 3, 4, 5, 6].map((index) => ({
        confidence: 0.7,
        evidence: [
          {
            capturedAt: '2026-01-15T08:00:00.000Z',
            messageIds: ['msg-1'],
            quote: 'User says: 我习惯先把边界写清楚再推进。',
            rationale: 'User states that the scope is defined before acting.',
            sourceIds: ['topic-1'],
            traitRef: `bigFive.facets.${domain}${index}`,
            weight: 1,
          },
        ],
        facet: `${domain}${index}`,
        score: 0.6,
      })),
    ),
  },
  conclusion: 'Example conclusion derived from the supplied conversation.',
  evidence: [],
  mbti: {
    cognitiveFunctions: (
      [
        ['Ni', 5],
        ['Te', 4.5],
        ['Fi', 4],
        ['Se', 3.5],
        ['Ne', 3],
        ['Ti', 2.5],
        ['Fe', 2],
        ['Si', 1.5],
      ] as const
    ).map(([fn, strength], index) => ({
      confidence: 0.7,
      evidence: [],
      function: fn,
      position: index + 1,
      strength,
    })),
    stepIIFacets: [
      'abstract-concrete',
      'accommodating-assertive',
      'act-imagine',
      'adhoc-systematic',
      'administrator-entrepreneur',
      'aggressive-peaceful',
      'change-excitement-seeking',
      'compassionate-logical',
      'compliant-dominant',
      'considerate-forceful',
      'controlling-informative',
      'enjoy-abstract',
      'enthusiastic-quiet',
      'exhausting-relaxed',
      'inclusive-logical',
      'judicial-intellectual',
      'leisurely-busy',
      'literary-technical',
      'orderly-unrestricted',
      'reflective-reactive',
    ].map((pole) => ({ confidence: 0.7, evidence: [], pole, strength: 0.6 })),
    type: 'INTJ',
  },
};

const input = {
  messageIds: ['msg-1'],
  sessionDate: '2026-01-15T08:00:00.000Z',
  sourceIds: ['topic-1'],
};

const setupUser = async (userId: string) => {
  const db = await getTestDB();
  await db.delete(users).where(eq(users.id, userId));
  await db.insert(users).values({ id: userId });
  return db;
};

let extractCalls = 0;
let extractorOptions: Record<string, unknown> | undefined;
vi.mock('@/memory-user-memory/extractors/personality', async (importOriginal) => {
  const original = await importOriginal<typeof MemoryUserMemoryModule>();

  return {
    ...original,
    parseUserPersonalityDocument: original.parseUserPersonalityDocument,
    PersonalityExtractor: class {
      async structuredCall(options?: Record<string, unknown>) {
        extractCalls += 1;
        extractorOptions = options;
        return document;
      }
    },
  };
});

const runtimeForTest = async (): Promise<{
  model: string;
  runtimes: MemoryExtractionRuntimeOptions;
}> => ({ model: 'test-model', runtimes: { layerExtractor: {} as never } });

describe('UserPersonalityExtractionService', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    extractCalls = 0;
  });

  it('makes zero LLM calls and zero writes when the flag is disabled', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      featureFlags: { enableBenchmarkLoCoMo: false, enablePersonalityExtraction: false },
    } as any);
    const runtime = vi.fn(runtimeForTest);
    const db = { transaction: vi.fn() } as any;
    const service = new UserPersonalityExtractionService(db, runtime);

    await expect(service.extract('flag-off-user', input)).resolves.toEqual({
      reason: 'disabled',
      status: 'skipped',
    });
    expect(runtime).not.toHaveBeenCalled();
    expect(db.transaction).not.toHaveBeenCalled();
  });

  it('skips an empty round without resolving a runtime, calling a model or writing', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      featureFlags: { enableBenchmarkLoCoMo: false, enablePersonalityExtraction: true },
    } as any);
    const runtime = vi.fn(runtimeForTest);
    const db = { select: vi.fn(), transaction: vi.fn() } as any;
    const service = new UserPersonalityExtractionService(db, runtime);

    await expect(
      service.extract('empty-material-user', { messageIds: [], sourceIds: [] }),
    ).resolves.toEqual({ reason: 'no_material', status: 'skipped' });

    expect(runtime).not.toHaveBeenCalled();
    expect(extractCalls).toBe(0);
    expect(db.select).not.toHaveBeenCalled();
    expect(db.transaction).not.toHaveBeenCalled();
  });

  it('feeds the collected material into the extractor', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false, enablePersonalityExtraction: true },
    } as any);
    const userId = 'material-user';
    const db = await setupUser(userId);
    const service = new UserPersonalityExtractionService(
      db,
      runtimeForTest,
      () => new Date('2026-01-15T12:00:00.000Z'),
    );
    const material = {
      language: 'zh-CN',
      messageIds: ['msg-1', 'msg-2'],
      recentMessages:
        '<recent_messages count="2"><message id="msg-1" role="user">我习惯先把边界写清楚再推进。</message></recent_messages>',
      retrievedContexts: [
        '<user_memories><user_memories_context id="memory-1">User plans before acting.</user_memories_context></user_memories>',
      ],
      retrievedIdentitiesContext: '<user_memories_identities identities="0" />',
      sessionDate: '2026-01-15T08:00:00.000Z',
      sourceIds: ['topic-1'],
      topK: 10,
      username: 'User',
    };

    await expect(service.extract(userId, material)).resolves.toMatchObject({
      status: 'persisted',
      version: 1,
    });

    expect(extractorOptions).toMatchObject({
      language: 'zh-CN',
      messageIds: ['msg-1', 'msg-2'],
      recentMessages: material.recentMessages,
      retrievedContexts: material.retrievedContexts,
      retrievedIdentitiesContext: material.retrievedIdentitiesContext,
      sessionDate: '2026-01-15T08:00:00.000Z',
      sourceIds: ['topic-1'],
      topK: 10,
      username: 'User',
    });
  });

  it('replays the write transaction when a concurrent first insert wins the unique index', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false, enablePersonalityExtraction: true },
    } as any);
    const userId = 'insert-conflict-user';
    const realDb = await setupUser(userId);
    const transaction = vi
      .fn()
      .mockRejectedValueOnce(
        Object.assign(new Error('duplicate key value violates unique constraint'), {
          code: '23505',
        }),
      )
      .mockImplementationOnce((run: (tx: unknown) => Promise<unknown>) => realDb.transaction(run));
    const db = {
      select: vi.fn(() => ({ from: () => ({ where: () => ({ limit: async () => [] }) }) })),
      transaction,
    } as any;
    const service = new UserPersonalityExtractionService(db, runtimeForTest);

    await expect(service.extract(userId, input)).resolves.toMatchObject({
      status: 'persisted',
      version: 1,
    });

    expect(transaction).toHaveBeenCalledTimes(2);
    expect(
      await realDb.query.userPersonalityProfiles.findMany({
        where: eq(userPersonalityProfiles.userId, userId),
      }),
    ).toHaveLength(1);
  });
  it('skips a second extraction within 24h', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false, enablePersonalityExtraction: true },
    } as any);
    const userId = 'rate-limit-user';
    const db = await setupUser(userId);
    const runtime = vi.fn(runtimeForTest);
    const fixedNow = new Date('2026-01-15T12:00:00.000Z');
    const service = new UserPersonalityExtractionService(db, runtime, () => fixedNow);

    const first = await service.extract(userId, input);
    const second = await service.extract(userId, input);

    expect(first).toMatchObject({ status: 'persisted', version: 1 });
    expect(second).toEqual({ reason: 'within_interval', status: 'skipped' });
    expect(runtime).toHaveBeenCalledTimes(1);
    expect(extractCalls).toBe(1);
    expect(
      await db.query.userPersonalityProfiles.findMany({
        where: eq(userPersonalityProfiles.userId, userId),
      }),
    ).toHaveLength(1);
    expect(
      await db.query.userPersonalityProfileHistories.findMany({
        where: eq(userPersonalityProfileHistories.userId, userId),
      }),
    ).toHaveLength(1);
  });

  it('persists one revision and parses the stored document', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false, enablePersonalityExtraction: true },
    } as any);
    const userId = 'persist-user';
    const db = await setupUser(userId);
    const service = new UserPersonalityExtractionService(
      db,
      runtimeForTest,
      () => new Date('2026-01-15T12:00:00.000Z'),
    );

    const result = await service.extract(userId, input);
    const profile = await db.query.userPersonalityProfiles.findFirst({
      where: eq(userPersonalityProfiles.userId, userId),
    });
    const history = await db.query.userPersonalityProfileHistories.findFirst({
      where: eq(userPersonalityProfileHistories.userId, userId),
    });

    expect(result).toMatchObject({ previousVersion: null, status: 'persisted', version: 1 });
    expect(profile?.version).toBe(1);
    expect(history).toMatchObject({
      nextVersion: 1,
      previousVersion: null,
      sourceIds: ['topic-1'],
    });
    expect(() => parseUserPersonalityDocument(profile!.document, input)).not.toThrow();
  });

  it('serializes concurrent triggers without skipping versions', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false, enablePersonalityExtraction: true },
    } as any);
    const userId = 'concurrency-user';
    const db = await setupUser(userId);
    const service = new UserPersonalityExtractionService(db, runtimeForTest);

    const [left, right] = await Promise.all([
      service.extract(userId, input),
      service.extract(userId, input),
    ]);
    const profiles = await db.query.userPersonalityProfiles.findMany({
      where: eq(userPersonalityProfiles.userId, userId),
    });
    const histories = await db.query.userPersonalityProfileHistories.findMany({
      where: eq(userPersonalityProfileHistories.userId, userId),
    });

    expect([left.version, right.version].sort()).toEqual([1, 2]);
    expect(profiles).toHaveLength(1);
    expect(profiles[0].version).toBe(2);
    expect(histories.map((item) => item.nextVersion).sort()).toEqual([1, 2]);
    expect(histories.map((item) => item.previousVersion).sort()).toEqual([1, null]);
  });
});
