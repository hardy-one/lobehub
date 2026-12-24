// @vitest-environment node
import { eq } from 'drizzle-orm';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';

import { getTestDB } from '../../core/getTestDB';
import { agents, users } from '../../schemas';
import type { LobeChatDatabase } from '../../type';
import { AgentModel } from '../agent';

const serverDB: LobeChatDatabase = await getTestDB();
const userId = 'agent-task-model-snapshot-test-user';
const agentModel = new AgentModel(serverDB, userId);

const cleanup = async () => {
  await serverDB.delete(users).where(eq(users.id, userId));
};

beforeEach(async () => {
  await cleanup();
  await serverDB.insert(users).values({ id: userId });
});

afterEach(async () => {
  await cleanup();
});

describe('AgentModel task model snapshots', () => {
  it.each([
    ['codex', 'deepseek-flash'],
    ['pi', 'deepseek-flash'],
  ] as const)(
    'snapshots the %s default instead of the wrapper model',
    async (type, wrapperModel) => {
      await serverDB.insert(agents).values({
        agencyConfig: {
          heterogeneousProvider: { model: 'default', type },
        },
        id: `snapshot-${type}-default`,
        model: wrapperModel,
        provider: type,
        userId,
      });

      await expect(
        agentModel.getAgentSnapshotForTaskCreate(`snapshot-${type}-default`),
      ).resolves.toEqual({
        modelOverrideProvider: type,
        snapshot: { model: 'default', provider: type },
        visibility: 'public',
      });
    },
  );

  it('snapshots a specific heterogeneous model', async () => {
    await serverDB.insert(agents).values({
      agencyConfig: {
        heterogeneousProvider: { model: 'gpt-5.5', type: 'codex' },
      },
      id: 'snapshot-codex-pinned',
      model: 'deepseek-flash',
      provider: 'codex',
      userId,
    });

    await expect(
      agentModel.getAgentSnapshotForTaskCreate('snapshot-codex-pinned'),
    ).resolves.toEqual({
      modelOverrideProvider: 'codex',
      snapshot: { model: 'gpt-5.5', provider: 'codex' },
      visibility: 'public',
    });
  });

  it('snapshots the personal API binding instead of the wrapper pair', async () => {
    await serverDB.insert(agents).values({
      agencyConfig: {
        heterogeneousProvider: {
          apiConfig: { model: 'gpt-5.5', providerId: 'openai-personal' },
          authMode: 'api',
          type: 'codex',
        },
      },
      id: 'snapshot-codex-api',
      model: 'deepseek-flash',
      provider: 'codex',
      userId,
    });

    await expect(agentModel.getAgentSnapshotForTaskCreate('snapshot-codex-api')).resolves.toEqual({
      modelOverrideProvider: 'openai-personal',
      snapshot: { model: 'gpt-5.5', provider: 'openai-personal' },
      visibility: 'public',
    });
  });

  it('keeps the wrapper snapshot for a regular Agent', async () => {
    await serverDB.insert(agents).values({
      id: 'snapshot-regular-agent',
      model: 'gpt-5.5',
      provider: 'openai',
      userId,
    });

    await expect(
      agentModel.getAgentSnapshotForTaskCreate('snapshot-regular-agent'),
    ).resolves.toEqual({
      snapshot: { model: 'gpt-5.5', provider: 'openai' },
      visibility: 'public',
    });
  });
});
