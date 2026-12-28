// @vitest-environment node
import type * as MemoryUserMemoryModule from '@lobechat/memory-user-memory';
import { type MemoryExtractionRuntimeOptions } from '@lobechat/memory-user-memory';
import type { UserMemorySettings, UserPersonalityDocument } from '@lobechat/types';
import { eq } from 'drizzle-orm';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { getTestDB } from '@/database/core/getTestDB';
import {
  userPersonalityProfileHistories,
  userPersonalityProfiles,
  users,
  userSettings,
} from '@/database/schemas';

import { readPersonalityMetadataRevision, readPersonalityScanCursor } from '../progress';
import type { PersonalityExtractionOutcome, PersonalityExtractionSources } from '../service';
import { describeStoredSource, UserPersonalityExtractionService } from '../service';
import { isPersonalityAnalysisEnabled } from '../switch';
import {
  document,
  input,
  ledgerWithWindow,
  outcomeOf,
  userMessages,
} from './fixtures/personalityRound';

const { parseUserPersonalityDocument } =
  await import('../../../../../../../../packages/memory-user-memory/src/schemas/personality');

const configService = await import('@/server/globalConfig/parseMemoryExtractionConfig');

const setupUser = async (userId: string) => {
  const db = await getTestDB();
  await db.delete(users).where(eq(users.id, userId));
  await db.insert(users).values({ id: userId });
  return db;
};

const setupUserWithMemorySettings = async (userId: string, memory: UserMemorySettings) => {
  const db = await setupUser(userId);

  await db.insert(userSettings).values({ id: userId, memory });

  return db;
};

let extractCalls = 0;
let extractorConfig: Record<string, unknown> | undefined;
let extractorOptions: Record<string, unknown> | undefined;
let extractorHandler: (
  options?: Record<string, unknown>,
) => Promise<PersonalityExtractionOutcome> = async () => outcomeOf();

vi.mock('@/memory-user-memory/extractors/personality', async (importOriginal) => {
  const original = await importOriginal<typeof MemoryUserMemoryModule>();

  return {
    ...original,
    parseUserPersonalityDocument: original.parseUserPersonalityDocument,
    PersonalityExtractor: class {
      constructor(config: Record<string, unknown>) {
        extractorConfig = config;
      }

      async extract(options?: Record<string, unknown>) {
        extractCalls += 1;
        extractorOptions = options;
        return extractorHandler(options);
      }
    },
  };
});

const serviceWithDefaultHandler = (userId: string, db: Awaited<ReturnType<typeof getTestDB>>) =>
  new UserPersonalityExtractionService(db, runtimeForTest);

const runtimeForTest = async (): Promise<{
  conclusionModel: string;
  model: string;
  runtimes: MemoryExtractionRuntimeOptions;
}> => ({
  conclusionModel: 'test-conclusion-model',
  model: 'test-model',
  runtimes: { gatekeeper: {} as never, layerExtractor: {} as never },
});

describe('UserPersonalityExtractionService', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    extractCalls = 0;
    extractorConfig = undefined;
    extractorOptions = undefined;
    extractorHandler = async () => outcomeOf();
  });

  it('skips an empty round without resolving a runtime, calling a model or writing', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      featureFlags: { enableBenchmarkLoCoMo: false },
    } as any);
    const runtime = vi.fn(runtimeForTest);
    const db = { select: vi.fn(), transaction: vi.fn() } as any;
    const service = new UserPersonalityExtractionService(db, runtime);

    await expect(
      service.extract('empty-material-user', {
        messageIds: [],
        sourceIds: [],
        userMessageCount: 0,
      }),
    ).resolves.toEqual({ reason: 'no_material', status: 'skipped' });

    expect(runtime).not.toHaveBeenCalled();
    expect(extractCalls).toBe(0);
    expect(db.select).not.toHaveBeenCalled();
    expect(db.transaction).not.toHaveBeenCalled();
  });

  it('skips a switched-off user without resolving a runtime or calling a model', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      featureFlags: { enableBenchmarkLoCoMo: false },
    } as any);
    const runtime = vi.fn(runtimeForTest);
    const userId = 'switched-off-user';
    const db = await setupUserWithMemorySettings(userId, { personalityAnalysis: false });
    const service = new UserPersonalityExtractionService(db, runtime);

    await expect(service.extract(userId, input)).resolves.toEqual({
      reason: 'personality_disabled',
      status: 'skipped',
    });

    expect(runtime).not.toHaveBeenCalled();
    expect(extractCalls).toBe(0);
    expect(
      await db.query.userPersonalityProfiles.findMany({
        where: eq(userPersonalityProfiles.userId, userId),
      }),
    ).toHaveLength(0);
  });

  it('runs the round when the switch is explicitly on', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false },
    } as any);
    const userId = 'switched-on-user';
    const db = await setupUserWithMemorySettings(userId, { personalityAnalysis: true });
    const service = new UserPersonalityExtractionService(db, runtimeForTest);

    await expect(service.extract(userId, input)).resolves.toMatchObject({
      status: 'persisted',
      version: 1,
    });
    expect(extractCalls).toBe(1);
  });

  it('treats a failed settings read as disabled and warns', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false },
    } as any);
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {});
    const userId = 'settings-read-failure-user';
    const db = await setupUser(userId);
    const service = new UserPersonalityExtractionService(
      db,
      runtimeForTest,
      () => new Date('2026-01-15T12:00:00.000Z'),
      (targetUserId) =>
        isPersonalityAnalysisEnabled(targetUserId, () =>
          Promise.reject(new Error('connection terminated')),
        ),
    );

    await expect(service.extract(userId, input)).resolves.toEqual({
      reason: 'personality_disabled',
      status: 'skipped',
    });
    expect(extractCalls).toBe(0);
    expect(warn).toHaveBeenCalledWith(
      expect.stringContaining('treating personality analysis as disabled'),
      expect.objectContaining({ userId }),
    );
  });

  it('feeds the collected material and the previous document into the extractor', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false },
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
      messageIds: ['msg-1', 'msg-2', 'msg-3', 'msg-4', 'msg-5'],
      recentMessages: userMessages(5),
      retrievedContexts: [
        '<user_memories><user_memories_context id="memory-1">User plans before acting.</user_memories_context></user_memories>',
      ],
      retrievedIdentitiesContext: '<user_memories_identities identities="0" />',
      sessionDate: '2026-01-15T08:00:00.000Z',
      sourceIds: ['topic-1'],
      topK: 10,
      userMessageCount: 5,
      username: 'User',
    };

    // First round: there is no previous revision to hand over.
    await expect(service.extract(userId, material)).resolves.toMatchObject({
      status: 'persisted',
      version: 1,
    });
    expect(extractorOptions).toMatchObject({
      material,
      previousProfile: null,
    });

    const stored = await db.query.userPersonalityProfiles.findFirst({
      where: eq(userPersonalityProfiles.userId, userId),
    });

    // Second round: the stored document must arrive as the extractor's previous revision. The
    // round has to record new evidence, because an identical resolution is `no_change`.
    extractorHandler = async () => outcomeOf({ ledger: ledgerWithWindow() });
    await expect(service.extract(userId, material)).resolves.toMatchObject({
      status: 'persisted',
      version: 2,
    });
    expect(extractorOptions?.material).toMatchObject(material);
    expect(extractorOptions?.previousProfile).toEqual(stored?.document);
  });

  it('records where each half of the document came from in metadata.sources', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false },
    } as any);
    const userId = 'sources-user';
    const db = await setupUser(userId);
    const service = new UserPersonalityExtractionService(db, runtimeForTest);

    const first = await service.extract(userId, input);
    expect(first).toMatchObject({ sources: { bigFive: 'fresh', mbti: 'fresh' } });
    const afterFirst = await db.query.userPersonalityProfiles.findFirst({
      where: eq(userPersonalityProfiles.userId, userId),
    });
    expect(afterFirst?.metadata).toMatchObject({
      sources: { bigFive: 'fresh', mbti: 'fresh' },
    });

    // Second round: Big Five is measured again, MBTI is carried over from revision 1.
    extractorHandler = async () =>
      outcomeOf({
        ledger: ledgerWithWindow(),
        sources: { bigFive: 'fresh', mbti: 'carried-over' },
      });
    const second = await service.extract(userId, input);

    expect(second).toMatchObject({
      previousVersion: 1,
      sources: { bigFive: 'fresh', mbti: 'carried-over:1' },
      status: 'persisted',
      version: 2,
    });

    const profile = await db.query.userPersonalityProfiles.findFirst({
      where: eq(userPersonalityProfiles.userId, userId),
    });
    const latestHistory = await db.query.userPersonalityProfileHistories.findFirst({
      where: eq(userPersonalityProfileHistories.userId, userId),
      orderBy: (table, { desc }) => [desc(table.nextVersion)],
    });
    expect(profile?.metadata).toMatchObject({
      confirmation: { EI: { counted: ['m:msg-1'] } },
      // The behavioural-evidence ledger replaces the per-facet fingerprint window; it is stored
      // verbatim and is the only Big Five state.
      evidenceLedger: expect.objectContaining({
        indicatorSetVersion: 'bigfive-1',
        windows: expect.arrayContaining([
          expect.objectContaining({ entries: expect.any(Array), messageIds: ['msg-1'] }),
        ]),
      }),
      indicatorSetVersion: 'bigfive-1',
      material: {
        count: 5,
        cursorAt: '2026-01-15T08:00:00.000Z',
        cursorId: 'msg-5',
        lastRunAt: expect.any(String),
      },
      promptVersion: 'personality-extraction.v4',
      sources: { bigFive: 'fresh', mbti: 'carried-over:1' },
    });
    expect(latestHistory?.metadata).toMatchObject({
      sources: { bigFive: 'fresh', mbti: 'carried-over:1' },
    });
  });

  it('records which items were carried over and how the type was decided in metadata', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false },
    } as any);
    const userId = 'carried-over-metadata-user';
    const db = await setupUser(userId);
    const service = new UserPersonalityExtractionService(db, runtimeForTest);
    const typeSwitch = {
      applied: true,
      dimension: 'EI',
      from: 'I',
      reason: '2 consecutive clear rounds report E.',
      to: 'E',
    };

    extractorHandler = async () =>
      outcomeOf({
        ledger: ledgerWithWindow(),
        typeSwitch,
      });

    await expect(service.extract(userId, input)).resolves.toMatchObject({ status: 'persisted' });

    const profile = await db.query.userPersonalityProfiles.findFirst({
      where: eq(userPersonalityProfiles.userId, userId),
    });
    const history = await db.query.userPersonalityProfileHistories.findFirst({
      where: eq(userPersonalityProfileHistories.userId, userId),
    });

    // Rule 2 leaves its decision readable, and the ledger is the record of what was judged.
    expect(profile?.metadata).toMatchObject({
      evidenceLedger: expect.objectContaining({ indicatorSetVersion: 'bigfive-1' }),
      typeSwitch,
    });
    expect(history?.metadata).toMatchObject({
      evidenceLedger: expect.objectContaining({ indicatorSetVersion: 'bigfive-1' }),
      typeSwitch,
    });
  });

  it('skips a round below the three-message floor without moving the stored revision', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false },
    } as any);
    const userId = 'thin-material-user';
    const db = await setupUser(userId);
    const firstCapturedAt = new Date('2026-01-15T12:00:00.000Z');
    const firstRound = new UserPersonalityExtractionService(
      db,
      runtimeForTest,
      () => firstCapturedAt,
    );

    await expect(firstRound.extract(userId, input)).resolves.toMatchObject({
      status: 'persisted',
      version: 1,
    });

    const runtime = vi.fn(runtimeForTest);
    const secondRound = new UserPersonalityExtractionService(
      db,
      runtime,
      () => new Date('2026-02-15T12:00:00.000Z'),
    );

    await expect(
      secondRound.extract(userId, {
        messageIds: ['msg-1', 'msg-2'],
        recentMessages: userMessages(2),
        sourceIds: ['topic-1'],
        userMessageCount: 2,
      }),
    ).resolves.toEqual({ reason: 'insufficient_material', status: 'skipped' });

    // No runtime resolution and no extractor call for material below the floor.
    expect(runtime).not.toHaveBeenCalled();
    expect(extractCalls).toBe(1);

    const profile = await db.query.userPersonalityProfiles.findFirst({
      where: eq(userPersonalityProfiles.userId, userId),
    });
    expect(profile?.version).toBe(1);
    expect(profile?.capturedAt).toEqual(firstCapturedAt);
    expect(
      await db.query.userPersonalityProfileHistories.findMany({
        where: eq(userPersonalityProfileHistories.userId, userId),
      }),
    ).toHaveLength(1);
  });

  it('skips a round with three undetermined dimensions without advancing the stored revision', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false },
    } as any);
    const userId = 'insufficient-dimensions-user';
    const db = await setupUser(userId);
    const firstCapturedAt = new Date('2026-01-15T08:00:00.000Z');
    const service = new UserPersonalityExtractionService(db, runtimeForTest, () => firstCapturedAt);

    await expect(service.extract(userId, input)).resolves.toMatchObject({
      status: 'persisted',
      version: 1,
    });

    const undetermined = document.mbti.dimensions.map((judgement, index) =>
      index === 0
        ? judgement
        : { ...judgement, clarity: 'undetermined' as const, evidence: [], lean: 'undetermined' },
    );
    extractorHandler = async () =>
      outcomeOf({
        dimensions: undetermined,
        document: { ...document, mbti: { dimensions: undetermined, type: 'IXXX' } },
        insufficientDimensions: true,
      });

    await expect(
      service.extract(userId, {
        ...input,
        capturedAt: new Date('2026-02-15T12:00:00.000Z'),
      }),
    ).resolves.toEqual({ reason: 'insufficient_dimensions', status: 'skipped' });

    const profile = await db.query.userPersonalityProfiles.findFirst({
      where: eq(userPersonalityProfiles.userId, userId),
    });
    expect(profile?.version).toBe(1);
    expect(profile?.capturedAt).toEqual(firstCapturedAt);
    expect(profile?.document.mbti.type).toBe('INTJ');
    expect(
      await db.query.userPersonalityProfileHistories.findMany({
        where: eq(userPersonalityProfileHistories.userId, userId),
      }),
    ).toHaveLength(1);
  });

  it('reads a previous document written before dimensions existed', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false },
    } as any);
    const userId = 'legacy-document-user';
    const db = await setupUser(userId);
    const legacy = structuredClone(document);
    // A row written by the eight-function extractor has no `dimensions` field.
    Object.assign(legacy.mbti, {
      cognitiveFunctions: [
        { confidence: 0.7, evidence: [], function: 'Ni', position: 1, strength: 5 },
      ],
    });
    delete (legacy.mbti as Partial<UserPersonalityDocument['mbti']>).dimensions;

    await db.insert(userPersonalityProfiles).values({
      capturedAt: new Date('2026-01-15T08:00:00.000Z'),
      document: legacy,
      metadata: { model: 'legacy', promptVersion: 'personality-extraction' },
      userId,
      version: 1,
    });

    await expect(
      serviceWithDefaultHandler(userId, db).extract(userId, input),
    ).resolves.toMatchObject({ status: 'persisted', version: 2 });

    const previousProfile = extractorOptions?.previousProfile as
      { mbti?: Record<string, unknown> } | undefined;
    // The extractor receives the legacy document as-is; compatibility is a read concern, so the
    // service does not rewrite or reject it.
    expect(previousProfile?.mbti?.type).toBe(legacy.mbti.type);
    expect(previousProfile?.mbti?.dimensions).toBeUndefined();
    expect(previousProfile?.mbti?.cognitiveFunctions).toHaveLength(1);
  });

  it('runs a round that has exactly the minimum three User messages', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false },
    } as any);
    const userId = 'three-message-user';
    const db = await setupUser(userId);
    const service = new UserPersonalityExtractionService(db, runtimeForTest);

    await expect(
      service.extract(userId, {
        messageIds: ['msg-1', 'msg-2', 'msg-3'],
        recentMessages: userMessages(3),
        sourceIds: ['topic-1'],
        userMessageCount: 3,
      }),
    ).resolves.toMatchObject({ status: 'persisted', version: 1 });

    expect(extractCalls).toBe(1);
  });

  it('writes the conclusion with the profile writer model and records both models', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false, enablePersonalityExtraction: true },
    } as any);
    const userId = 'conclusion-model-user';
    const db = await setupUser(userId);
    const layerExtractorRuntime = { name: 'layer-extractor-runtime' } as never;
    const personaWriterRuntime = { name: 'persona-writer-runtime' } as never;
    const runtime = vi.fn(async () => ({
      conclusionModel: 'writer-model',
      model: 'analysis-model',
      runtimes: {
        gatekeeper: {} as never,
        layerExtractor: layerExtractorRuntime,
        personaWriter: personaWriterRuntime,
      },
    }));
    const service = new UserPersonalityExtractionService(db, runtime);

    await expect(service.extract(userId, input)).resolves.toMatchObject({
      status: 'persisted',
      version: 1,
    });

    // A/B score with the memory analysis model; C writes with the profile writer's pair.
    expect(extractorConfig).toMatchObject({
      conclusionModel: 'writer-model',
      conclusionModelRuntime: personaWriterRuntime,
      model: 'analysis-model',
      modelRuntime: layerExtractorRuntime,
    });

    const profile = await db.query.userPersonalityProfiles.findFirst({
      where: eq(userPersonalityProfiles.userId, userId),
    });
    // `model` keeps its historical meaning (the scoring model) so older rows stay comparable.
    expect(profile?.metadata).toMatchObject({
      conclusionModel: 'writer-model',
      model: 'analysis-model',
    });

    const history = await db.query.userPersonalityProfileHistories.findFirst({
      where: eq(userPersonalityProfileHistories.userId, userId),
    });
    expect(history?.metadata).toMatchObject({
      conclusionModel: 'writer-model',
      model: 'analysis-model',
    });
  });

  it('abandons the round when another revision landed before the write', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false },
    } as any);
    const userId = 'version-conflict-user';
    const db = await setupUser(userId);
    const service = new UserPersonalityExtractionService(db, runtimeForTest);

    await service.extract(userId, input);

    // Another round finishes while this round is still in its model calls.
    const competitor: UserPersonalityDocument = {
      ...document,
      conclusion: 'Competing round wrote this revision.',
    };
    const challenger: UserPersonalityDocument = {
      ...document,
      conclusion: 'This round lost the race and must not be stored.',
    };
    extractorHandler = async () => {
      await db
        .update(userPersonalityProfiles)
        .set({ document: competitor, version: 2 })
        .where(eq(userPersonalityProfiles.userId, userId));
      return outcomeOf({ document: challenger });
    };

    await expect(service.extract(userId, input)).resolves.toEqual({
      reason: 'version_conflict',
      status: 'skipped',
    });

    const profile = await db.query.userPersonalityProfiles.findFirst({
      where: eq(userPersonalityProfiles.userId, userId),
    });
    expect(profile?.version).toBe(2);
    expect(profile?.document.conclusion).toBe(competitor.conclusion);
    expect(
      await db.query.userPersonalityProfileHistories.findMany({
        where: eq(userPersonalityProfileHistories.userId, userId),
      }),
    ).toHaveLength(1);
  });

  it('persists a document without evidence instead of judging it here', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false },
    } as any);
    const userId = 'evidence-free-user';
    const db = await setupUser(userId);
    const service = new UserPersonalityExtractionService(db, runtimeForTest);

    extractorHandler = async () =>
      outcomeOf({
        document: {
          ...document,
          bigFive: {
            ...document.bigFive,
            facets: document.bigFive.facets.map((facet) => ({ ...facet, evidence: [] })),
          },
          mbti: {
            ...document.mbti,
            dimensions: document.mbti.dimensions.map((item) => ({ ...item, evidence: [] })),
          },
        },
      });

    await expect(service.extract(userId, input)).resolves.toMatchObject({
      status: 'persisted',
      version: 1,
    });
    expect(
      await db.query.userPersonalityProfiles.findMany({
        where: eq(userPersonalityProfiles.userId, userId),
      }),
    ).toHaveLength(1);
  });

  it('writes nothing when the first extraction throws', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false },
    } as any);
    const userId = 'first-round-failure-user';
    const db = await setupUser(userId);
    const service = new UserPersonalityExtractionService(db, runtimeForTest);

    extractorHandler = async () => {
      throw new Error('both extraction paths failed');
    };

    await expect(service.extract(userId, input)).rejects.toThrow('both extraction paths failed');

    expect(
      await db.query.userPersonalityProfiles.findMany({
        where: eq(userPersonalityProfiles.userId, userId),
      }),
    ).toHaveLength(0);
    expect(
      await db.query.userPersonalityProfileHistories.findMany({
        where: eq(userPersonalityProfileHistories.userId, userId),
      }),
    ).toHaveLength(0);
  });

  it('persists one revision and parses the stored document', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false },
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
      reasoning: document.conclusion,
      sourceIds: ['topic-1'],
    });
    expect(() => parseUserPersonalityDocument(profile!.document, input)).not.toThrow();
  });

  it('lets only one of two concurrent no_change rounds advance the metadata revision', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false },
    } as any);
    const userId = 'no-change-concurrency-user';
    const db = await setupUser(userId);
    const service = new UserPersonalityExtractionService(db, runtimeForTest);

    await expect(service.extract(userId, input)).resolves.toMatchObject({
      status: 'persisted',
      version: 1,
    });

    let release: () => void = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    let entered = 0;
    extractorHandler = async () => {
      entered += 1;
      if (entered === 2) release();
      await gate;
      return outcomeOf();
    };

    const [left, right] = await Promise.all([
      service.extract(userId, input),
      service.extract(userId, input),
    ]);
    const profile = await db.query.userPersonalityProfiles.findFirst({
      where: eq(userPersonalityProfiles.userId, userId),
    });

    // Both rounds saw the same unchanged document; only one metadata CAS may land.
    expect([left, right].map((item) => item.status).sort()).toEqual(['skipped', 'skipped']);
    const reasons = [left, right].map((item) => ('reason' in item ? item.reason : undefined));
    expect(reasons.filter((reason) => reason === 'no_change')).toHaveLength(1);
    expect(reasons.filter((reason) => reason === 'version_conflict')).toHaveLength(1);
    expect(profile?.version).toBe(1);
    expect(readPersonalityMetadataRevision(profile?.metadata)).toBe(2);
  });

  it('keeps only staged User samples the round did not consume', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false },
    } as any);
    const userId = 'staged-samples-consumed-user';
    const db = await setupUser(userId);
    await db.insert(userPersonalityProfiles).values({
      capturedAt: new Date('2026-01-15T08:00:00.000Z'),
      document,
      metadata: {
        revision: 3,
        scan: {
          cursorAt: '2026-01-15T08:00:00.000Z',
          cursorId: 'msg-5',
          lastRunAt: '2026-01-15T08:00:05.000Z',
        },
        stagedSamples: [
          {
            content: '我习惯先把边界写清楚再推进。',
            cost: 10,
            createdAt: '2026-01-15T08:00:00.000Z',
            id: 'msg-1',
          },
          {
            content: '一条尚未被本轮消费的用户消息。',
            cost: 10,
            createdAt: '2026-01-15T08:00:06.000Z',
            id: 'msg-unconsumed',
          },
        ],
      },
      userId,
      version: 1,
    });
    const service = new UserPersonalityExtractionService(db, runtimeForTest);

    await expect(service.extract(userId, input)).resolves.toMatchObject({
      status: 'persisted',
      version: 2,
    });

    const profile = await db.query.userPersonalityProfiles.findFirst({
      where: eq(userPersonalityProfiles.userId, userId),
    });
    const metadata = profile?.metadata as Record<string, unknown>;
    expect(readPersonalityMetadataRevision(metadata)).toBe(4);
    expect(metadata.stagedSamples).toEqual([expect.objectContaining({ id: 'msg-unconsumed' })]);
    expect(readPersonalityScanCursor(metadata.scan)?.cursorId).toBe('msg-5');
  });

  it('lets only one of two concurrent first rounds keep the revision', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false },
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

    expect([left.status, right.status].sort()).toEqual(['persisted', 'skipped']);
    expect([left, right].filter((item) => item.status === 'skipped')).toEqual([
      { reason: 'version_conflict', status: 'skipped' },
    ]);
    expect(profiles).toHaveLength(1);
    expect(profiles[0].version).toBe(1);
    expect(histories.map((item) => item.nextVersion)).toEqual([1]);
  });
});

describe('describeStoredSource', () => {
  it('names the revision a carried-over half came from', () => {
    expect(describeStoredSource('fresh', null)).toBe('fresh');
    expect(describeStoredSource('fresh', 3)).toBe('fresh');
    expect(describeStoredSource('carried-over', 3)).toBe('carried-over:3');
    expect(() => describeStoredSource('carried-over', null)).toThrow();
  });

  it('keeps the two source labels independent', () => {
    const sources: PersonalityExtractionSources = { bigFive: 'fresh', mbti: 'carried-over' };

    expect({
      bigFive: describeStoredSource(sources.bigFive, 2),
      mbti: describeStoredSource(sources.mbti, 2),
    }).toEqual({ bigFive: 'fresh', mbti: 'carried-over:2' });
  });
});
