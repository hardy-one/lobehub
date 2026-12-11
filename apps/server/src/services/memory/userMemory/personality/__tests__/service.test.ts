// @vitest-environment node
import type * as MemoryUserMemoryModule from '@lobechat/memory-user-memory';
import { type MemoryExtractionRuntimeOptions } from '@lobechat/memory-user-memory';
import type { UserMemorySettings, UserPersonalityDocument } from '@lobechat/types';
import { eq } from 'drizzle-orm';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { getTestDB } from '@/database/core/getTestDB';
import {
  messages,
  topics,
  userPersonalityProfileHistories,
  userPersonalityProfiles,
  users,
  userSettings,
} from '@/database/schemas';

import type { PersonalityExtractionOutcome, PersonalityExtractionSources } from '../service';
import { describeStoredSource, UserPersonalityExtractionService } from '../service';
import { isPersonalityAnalysisEnabled } from '../switch';

const { parseUserPersonalityDocument } =
  await import('../../../../../../../../packages/memory-user-memory/src/schemas/personality');

const configService = await import('@/server/globalConfig/parseMemoryExtractionConfig');

const document: UserPersonalityDocument = {
  bigFive: {
    aspects: [
      { aspect: 'O-Intellect', confidence: 0.7, score: 60 },
      { aspect: 'O-OpennessToExperience', confidence: 0.7, score: 60 },
      { aspect: 'C-Orderliness', confidence: 0.7, score: 60 },
      { aspect: 'C-Productivity', confidence: 0.7, score: 60 },
      { aspect: 'E-Assertiveness', confidence: 0.7, score: 60 },
      { aspect: 'E-Enthusiasm', confidence: 0.7, score: 60 },
      { aspect: 'A-Compassion', confidence: 0.7, score: 60 },
      { aspect: 'A-Politeness', confidence: 0.7, score: 60 },
      { aspect: 'N-Emotionality', confidence: 0.7, score: 60 },
      { aspect: 'N-Withdrawal', confidence: 0.7, score: 60 },
    ],
    domains: ['O', 'C', 'E', 'A', 'N'].map((domain) => ({
      confidence: 0.7,
      domain: domain as 'O' | 'C' | 'E' | 'A' | 'N',
      level: 'high' as const,
      score: 60,
    })),
    facets: ['O', 'C', 'E', 'A', 'N'].flatMap((domain) =>
      [1, 2, 3, 4, 5, 6].map((index) => ({
        confidence: 0.7,
        evidence: [
          {
            capturedAt: new Date('2026-01-15T08:00:00.000Z'),
            messageIds: ['msg-1'],
            quote: 'User says: 我习惯先把边界写清楚再推进。',
            rationale: 'User states that the scope is defined before acting.',
            sourceIds: ['topic-1'],
            traitRef: `bigFive.facets.${domain}${index}`,
            weight: 1,
          },
        ],
        facet: `${domain}${index}` as UserPersonalityDocument['bigFive']['facets'][number]['facet'],
        score: 60,
      })),
    ),
  },
  conclusion: 'Example conclusion derived from the supplied conversation.',
  mbti: {
    dimensions: (
      [
        ['EI', 'I'],
        ['SN', 'N'],
        ['TF', 'T'],
        ['JP', 'J'],
      ] as const
    ).map(([dimension, lean]) => ({ clarity: 'clear', dimension, evidence: [], lean })),
    type: 'INTJ',
  },
};

/** The same document with one facet score moved, so a round counts as a real change. */
const documentWithFacetScore = (score: number): UserPersonalityDocument => ({
  ...document,
  bigFive: {
    ...document.bigFive,
    facets: document.bigFive.facets.map((facet) =>
      facet.facet === 'O1' ? { ...facet, score } : facet,
    ),
  },
});

/** Renders `count` User-role messages, the material shape `formatRecentMessages` produces. */
const userMessages = (count: number): string =>
  `<recent_messages count="${count}">\n${Array.from(
    { length: count },
    (_, index) =>
      `<message id="msg-${index + 1}" role="user" created_at="2026-01-15T08:00:0${index}.000Z">我习惯先把边界写清楚再推进。</message>`,
  ).join('\n')}\n</recent_messages>`;

/** A round with exactly the minimum behavioural sample: five User messages. */
const input = {
  messageIds: ['msg-1', 'msg-2', 'msg-3', 'msg-4', 'msg-5'],
  recentMessages: userMessages(5),
  sessionDate: '2026-01-15T08:00:00.000Z',
  sourceIds: ['topic-1'],
  userMessageCount: 5,
};

const outcomeOf = (
  overrides: Partial<PersonalityExtractionOutcome> = {},
): PersonalityExtractionOutcome => ({
  carriedOver: { 'no-evidence': [], 'unattributed-evidence': [] },
  confirmation: {
    EI: { counted: ['m:msg-1'] },
    JP: { counted: ['m:msg-1'] },
    SN: { counted: ['m:msg-1'] },
    TF: { counted: ['m:msg-1'] },
  },
  dimensions: document.mbti.dimensions,
  document,
  facetConfirmation: { O1: { counted: ['m:msg-1'] } },
  insufficientDimensions: false,
  pending: {},
  reasoning: document.conclusion,
  sources: { bigFive: 'fresh', mbti: 'fresh' },
  typeSwitch: null,
  unmeasured: { facets: [] },
  warnings: [],
  ...overrides,
});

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
  runtimes: { layerExtractor: {} as never },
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
      service.extract('empty-material-user', { messageIds: [], sourceIds: [] }),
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
    // round has to produce a different document, because an identical one is `no_change`.
    extractorHandler = async () => outcomeOf({ document: documentWithFacetScore(61) });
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
        document: documentWithFacetScore(62),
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
      // The facet window is stored apart from the dimension window, both verbatim.
      facetConfirmation: { O1: { counted: ['m:msg-1'] } },
      material: { count: 5, newestMessageId: 'msg-5' },
      promptVersion: 'personality-extraction.v3',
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
        carriedOver: { 'no-evidence': ['O1'], 'unattributed-evidence': [] },
        typeSwitch,
        unmeasured: { facets: ['O2'] },
      });

    await expect(service.extract(userId, input)).resolves.toMatchObject({ status: 'persisted' });

    const profile = await db.query.userPersonalityProfiles.findFirst({
      where: eq(userPersonalityProfiles.userId, userId),
    });
    const history = await db.query.userPersonalityProfileHistories.findFirst({
      where: eq(userPersonalityProfileHistories.userId, userId),
    });

    // Rule 1 and rule 2 both leave their decision readable after the round has finished.
    expect(profile?.metadata).toMatchObject({
      carriedOver: { 'no-evidence': ['O1'], 'unattributed-evidence': [] },
      typeSwitch,
      unmeasured: { facets: ['O2'] },
    });
    expect(history?.metadata).toMatchObject({
      carriedOver: { 'no-evidence': ['O1'], 'unattributed-evidence': [] },
      typeSwitch,
      unmeasured: { facets: ['O2'] },
    });
  });

  it('skips a round with fewer than five User messages without moving the stored revision', async () => {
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
        messageIds: ['msg-1', 'msg-2', 'msg-3', 'msg-4'],
        recentMessages: userMessages(4),
        sourceIds: ['topic-1'],
        userMessageCount: 4,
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

    // The extractor receives the legacy document as-is; compatibility is a read concern, so the
    // service does not rewrite or reject it.
    expect(extractorOptions?.previousProfile?.mbti.type).toBe(legacy.mbti.type);
    expect(
      (extractorOptions?.previousProfile?.mbti as Record<string, unknown>).dimensions,
    ).toBeUndefined();
    expect(
      (extractorOptions?.previousProfile?.mbti as Record<string, unknown>).cognitiveFunctions,
    ).toHaveLength(1);
  });

  it('runs a round that has exactly five User messages', async () => {
    vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
      agentLayerExtractor: { provider: 'test-provider' },
      featureFlags: { enableBenchmarkLoCoMo: false },
    } as any);
    const userId = 'five-message-user';
    const db = await setupUser(userId);
    const service = new UserPersonalityExtractionService(db, runtimeForTest);

    await expect(
      service.extract(userId, {
        messageIds: ['msg-1', 'msg-2', 'msg-3', 'msg-4', 'msg-5'],
        recentMessages: userMessages(5),
        sourceIds: ['topic-1'],
        userMessageCount: 5,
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

  describe('material watermark', () => {
    /** One User message on its own topic, the minimum a watermark round needs to see. */
    const insertMessage = async (
      db: Awaited<ReturnType<typeof getTestDB>>,
      userId: string,
      params: { content: string; createdAt: Date; id: string; topicId: string },
    ) => {
      await db
        .insert(topics)
        .values({ id: params.topicId, title: 'planning', userId })
        .onConflictDoNothing();
      await db.insert(messages).values({
        content: params.content,
        createdAt: params.createdAt,
        id: params.id,
        role: 'user',
        topicId: params.topicId,
        userId,
      });
    };

    const configMock = () => {
      vi.spyOn(configService, 'parseMemoryExtractionConfig').mockReturnValue({
        agentLayerExtractor: { provider: 'test-provider' },
        featureFlags: { enableBenchmarkLoCoMo: false },
      } as any);
    };

    it('skips an unchanged material window without resolving a runtime or writing', async () => {
      configMock();
      const userId = 'watermark-unchanged-user';
      const db = await setupUser(userId);
      await insertMessage(db, userId, {
        content: '我习惯先把边界写清楚再推进。',
        createdAt: new Date('2026-01-15T08:00:00.000Z'),
        id: 'wm-msg-1',
        topicId: 'wm-topic-1',
      });

      const firstRound = new UserPersonalityExtractionService(db, runtimeForTest);
      await expect(firstRound.extract(userId, input)).resolves.toMatchObject({
        status: 'persisted',
        version: 1,
      });

      const runtime = vi.fn(runtimeForTest);
      const secondRound = new UserPersonalityExtractionService(db, runtime);
      const extractCallsBefore = extractCalls;

      // The same conversation, collected again: nothing new was written since the last revision.
      await expect(secondRound.extract(userId, input)).resolves.toEqual({
        reason: 'no_new_material',
        status: 'skipped',
      });

      expect(runtime).not.toHaveBeenCalled();
      expect(extractCalls).toBe(extractCallsBefore);

      const profiles = await db.query.userPersonalityProfiles.findMany({
        where: eq(userPersonalityProfiles.userId, userId),
      });
      const histories = await db.query.userPersonalityProfileHistories.findMany({
        where: eq(userPersonalityProfileHistories.userId, userId),
      });
      expect(profiles).toHaveLength(1);
      expect(profiles[0].version).toBe(1);
      expect(histories).toHaveLength(1);
    });

    it('updates only metadata when new material resolves to the same document', async () => {
      configMock();
      const userId = 'watermark-no-change-user';
      const db = await setupUser(userId);
      await insertMessage(db, userId, {
        content: '我习惯先把边界写清楚再推进。',
        createdAt: new Date('2026-01-15T08:00:00.000Z'),
        id: 'nc-msg-1',
        topicId: 'nc-topic-1',
      });

      const firstCapturedAt = new Date('2026-01-15T12:00:00.000Z');
      const service = new UserPersonalityExtractionService(
        db,
        runtimeForTest,
        () => firstCapturedAt,
      );
      await expect(service.extract(userId, input)).resolves.toMatchObject({
        status: 'persisted',
        version: 1,
      });

      const before = await db.query.userPersonalityProfiles.findFirst({
        where: eq(userPersonalityProfiles.userId, userId),
      });

      // A newer message exists, so the watermark lets the round run; the measurement, however,
      // resolves to exactly the stored document.
      await insertMessage(db, userId, {
        content: '这周我把发布拆成了三步。',
        createdAt: new Date('2026-01-16T09:00:00.000Z'),
        id: 'nc-msg-2',
        topicId: 'nc-topic-1',
      });

      const secondRound = new UserPersonalityExtractionService(
        db,
        runtimeForTest,
        () => new Date('2026-01-16T12:00:00.000Z'),
      );
      await expect(secondRound.extract(userId, input)).resolves.toEqual({
        reason: 'no_change',
        status: 'skipped',
      });

      const after = await db.query.userPersonalityProfiles.findFirst({
        where: eq(userPersonalityProfiles.userId, userId),
      });
      const histories = await db.query.userPersonalityProfileHistories.findMany({
        where: eq(userPersonalityProfileHistories.userId, userId),
      });

      // The revision itself is untouched: version, document and capturedAt all still describe
      // revision 1.
      expect(after?.version).toBe(1);
      expect(after?.capturedAt).toEqual(firstCapturedAt);
      expect(after?.document).toEqual(before?.document);
      expect(histories).toHaveLength(1);
      // Only the metadata moved: the window it consumed and the fingerprints it counted.
      expect(after?.metadata).toMatchObject({
        confirmation: { EI: { counted: ['m:msg-1'] } },
        facetConfirmation: { O1: { counted: ['m:msg-1'] } },
        material: { count: 5, newestMessageId: 'nc-msg-2' },
        promptVersion: before?.metadata?.promptVersion,
      });
    });

    it('withdraws a pending candidate when a new window resolves to the same document', async () => {
      configMock();
      const userId = 'no-change-pending-user';
      const db = await setupUser(userId);
      await insertMessage(db, userId, {
        content: '我习惯先把边界写清楚再推进。',
        createdAt: new Date('2026-01-15T08:00:00.000Z'),
        id: 'np-msg-1',
        topicId: 'np-topic-1',
      });

      // Round 1: a differing letter is waiting for its second clear round, so the revision is
      // stored with that candidate in `metadata.pending`.
      extractorHandler = async () => outcomeOf({ pending: { EI: { lean: 'E', rounds: 1 } } });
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

      // Round 2: the newer message lets the round run, the measurement resolves to exactly the
      // stored document, and the model withdrew its candidate: the material no longer supports it.
      await insertMessage(db, userId, {
        content: '这周我把发布拆成了三步。',
        createdAt: new Date('2026-01-16T09:00:00.000Z'),
        id: 'np-msg-2',
        topicId: 'np-topic-1',
      });
      extractorHandler = async () => outcomeOf({ pending: {} });
      const secondRound = new UserPersonalityExtractionService(
        db,
        runtimeForTest,
        () => new Date('2026-01-16T12:00:00.000Z'),
      );
      await expect(secondRound.extract(userId, input)).resolves.toEqual({
        reason: 'no_change',
        status: 'skipped',
      });

      const after = await db.query.userPersonalityProfiles.findFirst({
        where: eq(userPersonalityProfiles.userId, userId),
      });
      const histories = await db.query.userPersonalityProfileHistories.findMany({
        where: eq(userPersonalityProfileHistories.userId, userId),
      });

      // Regression: `no_change` used to spread the previous metadata, so a withdrawn candidate
      // survived and the next round counted it as an already-waiting round.
      expect(after?.metadata?.pending).toEqual({});
      // The revision itself still means what `no_change` promises: same version, same time, no
      // history row.
      expect(after?.version).toBe(1);
      expect(after?.capturedAt).toEqual(firstCapturedAt);
      expect(histories).toHaveLength(1);

      // Round 3: a single round reporting the candidate letter again. It would reach the two-round
      // switch threshold only if the withdrawn candidate were still handed back, so the extractor
      // must receive no candidate at all.
      await insertMessage(db, userId, {
        content: '我喜欢先把方案讲清楚再动手。',
        createdAt: new Date('2026-01-17T09:00:00.000Z'),
        id: 'np-msg-3',
        topicId: 'np-topic-1',
      });
      extractorHandler = async () => outcomeOf({ pending: { EI: { lean: 'E', rounds: 1 } } });
      await new UserPersonalityExtractionService(db, runtimeForTest).extract(userId, input);

      expect(extractorOptions?.previousPending).toEqual({});
    });

    it('writes a new revision when new material changes the document', async () => {
      configMock();
      const userId = 'watermark-changed-user';
      const db = await setupUser(userId);
      await insertMessage(db, userId, {
        content: '我习惯先把边界写清楚再推进。',
        createdAt: new Date('2026-01-15T08:00:00.000Z'),
        id: 'ch-msg-1',
        topicId: 'ch-topic-1',
      });

      const service = new UserPersonalityExtractionService(db, runtimeForTest);
      await service.extract(userId, input);

      await insertMessage(db, userId, {
        content: '我这次直接开工，边界边做边补。',
        createdAt: new Date('2026-01-16T09:00:00.000Z'),
        id: 'ch-msg-2',
        topicId: 'ch-topic-1',
      });
      extractorHandler = async () => outcomeOf({ document: documentWithFacetScore(64) });

      await expect(service.extract(userId, input)).resolves.toMatchObject({
        status: 'persisted',
        version: 2,
      });

      const profiles = await db.query.userPersonalityProfiles.findMany({
        where: eq(userPersonalityProfiles.userId, userId),
      });
      const histories = await db.query.userPersonalityProfileHistories.findMany({
        where: eq(userPersonalityProfileHistories.userId, userId),
      });
      expect(profiles).toHaveLength(1);
      expect(profiles[0].version).toBe(2);
      expect(profiles[0].metadata).toMatchObject({
        material: { newestMessageId: 'ch-msg-2' },
      });
      expect(histories.map((item) => item.nextVersion).sort()).toEqual([1, 2]);
    });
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
