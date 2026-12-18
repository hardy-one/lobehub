// @vitest-environment node
import { TRPCError } from '@trpc/server';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type * as PersonalityModels from '@/database/models/userMemory/personality';
import {
  UserPersonalityProfileNotFoundError,
  UserPersonalityVersionNotFoundError,
} from '@/database/models/userMemory/personality';
import { createCallerFactory } from '@/libs/trpc/lambda';
import { createContextInner } from '@/libs/trpc/lambda/context';

import { personalityRouter } from './personality';

const mocks = vi.hoisted(() => ({
  delete: vi.fn(),
  getHistoryDetail: vi.fn(),
  getProfile: vi.fn(),
  getServerDB: vi.fn(),
  listHistory: vi.fn(),
  rollback: vi.fn(),
}));

vi.mock('@/database/core/db-adaptor', () => ({ getServerDB: mocks.getServerDB }));

vi.mock('@/database/models/userMemory/personality', async (importOriginal) => {
  const actual = await importOriginal<typeof PersonalityModels>();

  return {
    ...actual,
    UserPersonalityModel: vi.fn().mockImplementation(function () {
      return {
        delete: mocks.delete,
        getHistoryDetail: mocks.getHistoryDetail,
        getProfile: mocks.getProfile,
        listHistory: mocks.listHistory,
        rollback: mocks.rollback,
      };
    }),
  };
});

const createCaller = createCallerFactory(personalityRouter);

const caller = async (workspaceId?: string) =>
  createCaller(await createContextInner({ userId: 'personality-user', workspaceId }));

const profileFixture = {
  document: { conclusion: 'current' },
  metadata: { model: 'test-model' },
  state: 'persistent',
  updatedAt: new Date('2026-12-05T00:00:00.000Z'),
  userId: 'personality-user',
  version: 3,
};

beforeEach(() => {
  vi.clearAllMocks();
  mocks.getServerDB.mockResolvedValue({ kind: 'server-db' });
});

describe('personalityRouter', () => {
  it('exposes exactly the five contracted procedures', () => {
    const procedures = (personalityRouter as any)._def.procedures as Record<string, any>;

    expect(Object.keys(procedures).sort()).toEqual([
      'delete',
      'getHistoryDetail',
      'getProfile',
      'listHistory',
      'rollback',
    ]);
    expect(procedures.delete._def.type).toBe('mutation');
    expect(procedures.getHistoryDetail._def.type).toBe('query');
    expect(procedures.getProfile._def.type).toBe('query');
    expect(procedures.listHistory._def.type).toBe('query');
    expect(procedures.rollback._def.type).toBe('mutation');
  });

  it('returns a null profile when the user has no personality profile', async () => {
    mocks.getProfile.mockResolvedValue(undefined);

    await expect((await caller()).getProfile()).resolves.toEqual({ profile: null });
  });

  it('returns the current profile with its complete document', async () => {
    mocks.getProfile.mockResolvedValue(profileFixture);

    await expect((await caller()).getProfile()).resolves.toEqual({
      profile: { ...profileFixture, metadataState: { pending: {}, typeSwitch: null } },
    });
  });

  it('derives the Big Five observations from the profile evidence ledger', async () => {
    const metadata = {
      ...profileFixture.metadata,
      evidenceLedger: {
        indicatorSetVersion: 'bigfive-1',
        rollup: {
          'A1-a': {
            firstSeenAt: '2026-12-01T00:00:00.000Z',
            hit: 3,
            lastSeenAt: '2026-12-02T00:00:00.000Z',
            miss: 1,
            nA: 0,
            pending: 0,
          },
        },
        version: 1,
        windows: [],
      },
    };
    mocks.getProfile.mockResolvedValue({ ...profileFixture, metadata });

    const result = await (await caller()).getProfile();

    expect(result.profile?.observations).toHaveLength(30);
    expect(result.profile?.observations?.find((item) => item.facet === 'A1')).toEqual({
      answeredIndicators: 1,
      coverage: 'half',
      facet: 'A1',
      hit: 3,
      miss: 1,
      n: 4,
      nA: 0,
      pending: 0,
      tier: 'moderate',
      totalIndicators: 3,
    });
  });

  it('leaves observations absent for a row written before the ledger existed', async () => {
    mocks.getProfile.mockResolvedValue(profileFixture);

    const result = await (await caller()).getProfile();

    expect(result.profile).not.toHaveProperty('observations');
  });

  it('exposes pending and typeSwitch from profile metadata without changing the source', async () => {
    const pending = { TF: { lean: 'F', rounds: 1 } };
    const typeSwitch = {
      applied: true,
      dimension: 'EI',
      from: 'I',
      reason: '2 consecutive clear rounds report E',
      to: 'E',
    };
    mocks.getProfile.mockResolvedValue({
      ...profileFixture,
      metadata: { ...profileFixture.metadata, pending, typeSwitch },
    });

    await expect((await caller()).getProfile()).resolves.toEqual({
      profile: {
        ...profileFixture,
        metadata: { ...profileFixture.metadata, pending, typeSwitch },
        metadataState: { pending, typeSwitch },
      },
    });
  });

  it('returns empty metadata state when pending and typeSwitch are missing', async () => {
    mocks.getProfile.mockResolvedValue(profileFixture);

    await expect((await caller()).getProfile()).resolves.toEqual({
      profile: { ...profileFixture, metadataState: { pending: {}, typeSwitch: null } },
    });
  });

  it('ignores malformed pending and typeSwitch values in older metadata', async () => {
    mocks.getProfile.mockResolvedValue({
      ...profileFixture,
      metadata: {
        pending: { TF: { lean: 'F' }, EI: { lean: 'E', rounds: 1 } },
        typeSwitch: { dimension: 'TF', from: 'T', to: 'F' },
      },
    });

    await expect((await caller()).getProfile()).resolves.toEqual({
      profile: {
        ...profileFixture,
        metadata: {
          pending: { TF: { lean: 'F' }, EI: { lean: 'E', rounds: 1 } },
          typeSwitch: { dimension: 'TF', from: 'T', to: 'F' },
        },
        metadataState: { pending: { EI: { lean: 'E', rounds: 1 } }, typeSwitch: null },
      },
    });
  });

  it('passes the paging input through and returns items with a next cursor', async () => {
    const page = {
      items: [
        {
          createdAt: new Date('2026-12-05T00:00:00.000Z'),
          editedBy: 'agent',
          id: 'history-1',
          nextVersion: 3,
          previousVersion: 2,
          sourceIds: ['source-1'],
        },
      ],
      nextCursor: 'cursor-2',
    };
    mocks.listHistory.mockResolvedValue(page);

    await expect((await caller()).listHistory({ cursor: 'cursor-1', limit: 10 })).resolves.toEqual(
      page,
    );
    expect(mocks.listHistory).toHaveBeenCalledWith({ cursor: 'cursor-1', limit: 10 });
  });

  it('defaults the history page size to 20 and rejects more than 50', async () => {
    mocks.listHistory.mockResolvedValue({ items: [] });

    await (await caller()).listHistory({});
    expect(mocks.listHistory).toHaveBeenCalledWith({ limit: 20 });

    await expect((await caller()).listHistory({ limit: 51 })).rejects.toMatchObject({
      code: 'BAD_REQUEST',
    });
  });

  it('returns one history detail and maps a missing one to NOT_FOUND', async () => {
    const item = {
      createdAt: new Date('2026-12-05T00:00:00.000Z'),
      diff: [],
      document: { conclusion: 'v1' },
      editedBy: 'agent',
      id: 'history-1',
      memoryIds: ['memory-1'],
      metadata: { model: 'test-model' },
      nextVersion: 1,
      previousVersion: null,
      reasoning: 'initial',
      sourceIds: ['source-1'],
    };
    mocks.getHistoryDetail.mockResolvedValueOnce(item);

    await expect((await caller()).getHistoryDetail({ id: 'history-1' })).resolves.toEqual({
      item: { ...item, metadataState: { pending: {}, typeSwitch: null } },
    });

    mocks.getHistoryDetail.mockResolvedValueOnce(undefined);
    await expect((await caller()).getHistoryDetail({ id: 'missing' })).rejects.toMatchObject({
      code: 'NOT_FOUND',
    });
  });

  it('exposes pending and typeSwitch for a history detail and defaults them when absent', async () => {
    const item = {
      createdAt: new Date('2026-12-05T00:00:00.000Z'),
      diff: [],
      document: { conclusion: 'v1' },
      editedBy: 'agent',
      id: 'history-1',
      memoryIds: ['memory-1'],
      metadata: {
        pending: { SN: { lean: 'N', rounds: 1 } },
        typeSwitch: {
          applied: true,
          dimension: 'SN',
          from: 'S',
          reason: '2 consecutive clear rounds report N',
          to: 'N',
        },
      },
      nextVersion: 1,
      previousVersion: null,
      reasoning: 'initial',
      sourceIds: ['source-1'],
    };
    mocks.getHistoryDetail.mockResolvedValueOnce(item);

    const pending = { SN: { lean: 'N', rounds: 1 } };
    const typeSwitch = item.metadata.typeSwitch;
    await expect((await caller()).getHistoryDetail({ id: 'history-1' })).resolves.toEqual({
      item: { ...item, metadataState: { pending, typeSwitch } },
    });

    const legacy = { ...item, metadata: { model: 'test-model' } };
    mocks.getHistoryDetail.mockResolvedValueOnce(legacy);
    await expect((await caller()).getHistoryDetail({ id: 'history-2' })).resolves.toEqual({
      item: { ...legacy, metadataState: { pending: {}, typeSwitch: null } },
    });
  });

  it('deletes the current profile and history through the shared model', async () => {
    mocks.delete.mockResolvedValue(undefined);

    await expect((await caller()).delete()).resolves.toEqual({ success: true });
    expect(mocks.delete).toHaveBeenCalledOnce();
  });

  it('propagates a delete failure instead of reporting success', async () => {
    mocks.delete.mockRejectedValue(new Error('delete failed'));

    await expect((await caller()).delete()).rejects.toThrow('delete failed');
  });

  it('returns the new version produced by a rollback', async () => {
    mocks.rollback.mockResolvedValue({ version: 4 });

    await expect((await caller()).rollback({ toVersion: 1 })).resolves.toEqual({ version: 4 });
    expect(mocks.rollback).toHaveBeenCalledWith(1);
  });

  it.each([
    ['a missing target version', new UserPersonalityVersionNotFoundError(99)],
    ['a missing profile', new UserPersonalityProfileNotFoundError()],
  ])('reports %s as NOT_FOUND instead of succeeding silently', async (_name, error) => {
    mocks.rollback.mockRejectedValue(error);

    await expect((await caller()).rollback({ toVersion: 1 })).rejects.toMatchObject({
      code: 'NOT_FOUND',
    });
  });

  it('refuses every procedure in a workspace-scoped request without touching the model', async () => {
    const scoped = await caller('workspace-1');

    await expect(scoped.getProfile()).rejects.toBeInstanceOf(TRPCError);
    await expect(scoped.getProfile()).rejects.toMatchObject({ code: 'FORBIDDEN' });
    await expect(scoped.listHistory({})).rejects.toMatchObject({ code: 'FORBIDDEN' });
    await expect(scoped.getHistoryDetail({ id: 'history-1' })).rejects.toMatchObject({
      code: 'FORBIDDEN',
    });
    await expect(scoped.rollback({ toVersion: 1 })).rejects.toMatchObject({ code: 'FORBIDDEN' });
    await expect(scoped.delete()).rejects.toMatchObject({ code: 'FORBIDDEN' });

    expect(mocks.getProfile).not.toHaveBeenCalled();
    expect(mocks.listHistory).not.toHaveBeenCalled();
    expect(mocks.getHistoryDetail).not.toHaveBeenCalled();
    expect(mocks.delete).not.toHaveBeenCalled();
    expect(mocks.rollback).not.toHaveBeenCalled();
  });
});
