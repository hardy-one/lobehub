// @vitest-environment node
import { eq } from 'drizzle-orm';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';

import { getTestDB } from '@/database/core/getTestDB';
import type { AgentModel } from '@/database/models/agent';
import { agents, users } from '@/database/schemas';
import type { LobeChatDatabase } from '@/database/type';

import { TaskService } from './index';

const serverDB: LobeChatDatabase = await getTestDB();
const userId = 'task-create-model-snapshot-test-user';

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

const seedAgent = async (
  id: string,
  values: {
    agencyConfig?: Parameters<AgentModel['create']>[0]['agencyConfig'];
    model: string;
    provider: string;
  },
) => {
  await serverDB.insert(agents).values({ id, userId, ...values });
};

describe('TaskService.createTask heterogeneous model snapshots', () => {
  it.each(['codex', 'pi'] as const)(
    'does not copy the %s wrapper model into the Task config',
    async (type) => {
      const agentId = `agent-${type}-default`;
      await seedAgent(agentId, {
        agencyConfig: {
          heterogeneousProvider: { model: 'default', type },
        },
        model: 'deepseek-flash',
        provider: type,
      });

      const task = await new TaskService(serverDB, userId).createTask({
        assigneeAgentId: agentId,
        instruction: 'Use the CLI default model',
      });

      expect(task.config).toEqual({ model: 'default', provider: type });
      expect(task.config).not.toMatchObject({ model: 'deepseek-flash' });
    },
  );

  it('pins a specific heterogeneous model at creation', async () => {
    const agentId = 'agent-codex-pinned';
    await seedAgent(agentId, {
      agencyConfig: {
        heterogeneousProvider: { model: 'gpt-5.5', type: 'codex' },
      },
      model: 'deepseek-flash',
      provider: 'codex',
    });

    const task = await new TaskService(serverDB, userId).createTask({
      assigneeAgentId: agentId,
      instruction: 'Use the pinned model',
    });

    expect(task.config).toEqual({ model: 'gpt-5.5', provider: 'codex' });

    await serverDB
      .update(agents)
      .set({
        agencyConfig: {
          heterogeneousProvider: { model: 'gpt-6', type: 'codex' },
        },
      })
      .where(eq(agents.id, agentId));

    const persisted = await new TaskService(serverDB, userId).getTaskDetail(task.id);
    expect(persisted?.config).toEqual({ model: 'gpt-5.5', provider: 'codex' });
  });

  it('keeps an explicit model-only override on a heterogeneous Agent', async () => {
    const agentId = 'agent-codex-override';
    await seedAgent(agentId, {
      agencyConfig: {
        heterogeneousProvider: { model: 'default', type: 'codex' },
      },
      model: 'deepseek-flash',
      provider: 'codex',
    });

    const task = await new TaskService(serverDB, userId).createTask({
      assigneeAgentId: agentId,
      config: { model: 'gpt-5.5' },
      instruction: 'Override the Task model',
    });

    expect(task.config).toEqual({ model: 'gpt-5.5', provider: 'codex' });
  });

  it('snapshots a personal API binding instead of the wrapper pair', async () => {
    const agentId = 'agent-codex-api';
    await seedAgent(agentId, {
      agencyConfig: {
        heterogeneousProvider: {
          apiConfig: { model: 'gpt-5.5', providerId: 'openai-personal' },
          authMode: 'api',
          type: 'codex',
        },
      },
      model: 'deepseek-flash',
      provider: 'codex',
    });

    const task = await new TaskService(serverDB, userId).createTask({
      assigneeAgentId: agentId,
      instruction: 'Use the API binding',
    });

    expect(task.config).toEqual({ model: 'gpt-5.5', provider: 'openai-personal' });
  });

  it('keeps the wrapper snapshot for a regular Agent', async () => {
    const agentId = 'agent-regular';
    await seedAgent(agentId, {
      model: 'gpt-5.5',
      provider: 'openai',
    });

    const task = await new TaskService(serverDB, userId).createTask({
      assigneeAgentId: agentId,
      instruction: 'Use the regular Agent model',
    });

    expect(task.config).toEqual({ model: 'gpt-5.5', provider: 'openai' });
  });
});
