// @vitest-environment node
import { agentBotProviders, agents, users, workspaces } from '@lobechat/database/schemas';
import { getTestDB } from '@lobechat/database/test-utils';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { AgentBotProviderModel } from '@/database/models/agentBotProvider';

import { BotMessageRouter } from './index';
import {
  mockCreateOrGetPairingRequest,
  mockDeletePairingRequest,
  mockGetBotFeatureAccessState,
  mockGetMessenger,
  mockGetServerDB,
  mockInitWithEnvKey,
  mockOnNewMention,
  mockOnNewMessage,
  mockPeekPairingRequest,
  resetBotMessageRouterMocks,
} from './testUtils';

const mockSubmitBotFeedback = vi.hoisted(() => vi.fn());
const mockClaimOwnerBindingCode = vi.hoisted(() => vi.fn());
const mockCompleteOwnerBindingCode = vi.hoisted(() => vi.fn());
const mockReleaseOwnerBindingCode = vi.hoisted(() => vi.fn());

vi.mock('../feedbackSubmit', () => ({ submitBotFeedback: mockSubmitBotFeedback }));
vi.mock('../ownerBindingStore', () => ({
  claimOwnerBindingCode: mockClaimOwnerBindingCode,
  completeOwnerBindingCode: mockCompleteOwnerBindingCode,
  releaseOwnerBindingCode: mockReleaseOwnerBindingCode,
}));
vi.mock('@/database/core/db-adaptor', async () => (await import('./testUtils')).dbAdaptorModule());
vi.mock('../dmPairingStore', async () => (await import('./testUtils')).dmPairingStoreModule());
vi.mock('@/server/modules/KeyVaultsEncrypt', async () =>
  (await import('./testUtils')).keyVaultsEncryptModule(),
);
vi.mock('@/server/modules/AgentRuntime/redis', async () =>
  (await import('./testUtils')).redisModule(),
);
vi.mock('@/business/server/bot/featureAccess', async () =>
  (await import('./testUtils')).featureAccessModule(),
);
vi.mock('@/envs/app', async () => (await import('./testUtils')).appModule());
vi.mock('@chat-adapter/state-ioredis', async () =>
  (await import('./testUtils')).stateIoredisModule(),
);
vi.mock('chat', async () => (await import('./testUtils')).chatModule());
vi.mock('../deferredMessages', async () => (await import('./testUtils')).deferredMessagesModule());
vi.mock('../mergeMessages', async (importOriginal) =>
  (await import('./testUtils')).mergeMessagesModule(importOriginal),
);
vi.mock('@/server/services/aiAgent', async () => (await import('./testUtils')).aiAgentModule());
vi.mock('../AgentBridgeService', async () =>
  (await import('./testUtils')).agentBridgeServiceModule(),
);
vi.mock('../platforms', async () => (await import('./testUtils')).platformsModule());

const testDb = await getTestDB();

const USER_ID = 'qq-approve-db-user';
const AGENT_ID = 'qq-approve-db-agent';
const WORKSPACE_ID = 'qq-approve-db-workspace';
const WORKSPACE_APP_ID = 'qq-approve-db-workspace-app';
const PERSONAL_APP_ID = 'qq-approve-db-personal-app';
const OWNER_ID = 'qq-owner-openid';
const GROUP_ID = 'qq-group-openid';
const PAIRING_CODE = 'PAIR123';

const gateKeeper = {
  decrypt: async (ciphertext: string) => ({ plaintext: ciphertext }),
  encrypt: async (plaintext: string) => plaintext,
};

const groupPairingEntry = (applicationId: string) => ({
  applicantUserId: GROUP_ID,
  applicantUserName: 'Member',
  applicationId,
  code: PAIRING_CODE,
  createdAt: 1_700_000_000_000,
  platform: 'qq',
  replyLocale: 'en-US' as const,
  scope: 'group' as const,
  targetChannelId: GROUP_ID,
  threadId: `qq:group:${GROUP_ID}`,
  userId: USER_ID,
  workspaceId: applicationId === WORKSPACE_APP_ID ? WORKSPACE_ID : undefined,
});

const seedProvider = async (applicationId: string, workspaceId?: string) => {
  const model = new AgentBotProviderModel(testDb, USER_ID, undefined, workspaceId);

  return model.create({
    agentId: AGENT_ID,
    applicationId,
    credentials: { appSecret: 'secret' },
    platform: 'qq',
    settings: {
      allowFrom: [{ id: OWNER_ID, name: 'Owner' }],
      groupAllowFrom: [{ id: 'qq-existing-group', name: 'Existing group' }],
      groupPolicy: 'pairing',
      userId: OWNER_ID,
    },
  });
};

const registerRouter = async (applicationId: string) => {
  const router = new BotMessageRouter();
  await router.getWebhookHandler(
    'qq',
    applicationId,
  )(new Request('https://example.com/webhook', { body: '{}', method: 'POST' }));

  const mention = mockOnNewMention.mock.calls.at(-1)?.[0] as
    ((thread: any, message: any) => Promise<void>) | undefined;
  const textCommand = mockOnNewMessage.mock.calls.find(
    (call) => call[0] instanceof RegExp && call[0].source.includes('feedback'),
  )?.[1] as ((thread: any, message: any) => Promise<void>) | undefined;

  if (!mention || !textCommand) throw new Error('QQ handlers were not registered');

  return { mention, textCommand };
};

const groupThread = () => ({
  channelId: GROUP_ID,
  id: `qq:group:${GROUP_ID}`,
  isDM: false,
  post: vi.fn().mockResolvedValue(undefined),
  setState: vi.fn().mockResolvedValue(undefined),
});

const ownerThread = () => ({
  channelId: OWNER_ID,
  id: `qq:c2c:${OWNER_ID}`,
  isDM: true,
  post: vi.fn().mockResolvedValue(undefined),
  setState: vi.fn().mockResolvedValue(undefined),
});

const runGroupApproval = async (applicationId: string, workspaceId?: string) => {
  const provider = await seedProvider(applicationId, workspaceId);
  const { mention, textCommand } = await registerRouter(applicationId);

  mockCreateOrGetPairingRequest.mockResolvedValueOnce({
    code: PAIRING_CODE,
    reused: false,
    status: 'created',
  });
  await mention(groupThread(), {
    author: { isBot: false, userId: 'qq-member-openid', userName: 'Member' },
    isMention: true,
    raw: {
      author: {
        id: 'qq-member-openid',
        member_openid: 'qq-member-openid',
        member_role: 'member',
      },
    },
    text: '@bot hello',
  });

  expect(mockCreateOrGetPairingRequest).toHaveBeenCalledWith(
    expect.objectContaining({
      applicant: expect.objectContaining({
        applicantUserId: GROUP_ID,
        scope: 'group',
        targetChannelId: GROUP_ID,
      }),
      applicationId,
      platform: 'qq',
    }),
  );

  mockPeekPairingRequest.mockResolvedValueOnce(groupPairingEntry(applicationId));
  const approveThread = ownerThread();
  await textCommand(approveThread, {
    author: { isBot: false, userId: OWNER_ID, userName: 'Owner' },
    text: `/approve ${PAIRING_CODE}`,
  });

  const model = new AgentBotProviderModel(testDb, USER_ID, undefined, workspaceId);
  const saved = await model.findById(provider.id);

  expect(saved?.settings).toEqual(
    expect.objectContaining({
      groupAllowFrom: [
        { id: 'qq-existing-group', name: 'Existing group' },
        { id: GROUP_ID, name: 'Member' },
      ],
    }),
  );
  expect(mockDeletePairingRequest).toHaveBeenCalledWith(
    expect.objectContaining({
      applicationId,
      applicantUserId: GROUP_ID,
      code: PAIRING_CODE,
      scope: 'group',
    }),
  );
  expect(mockGetMessenger).toHaveBeenCalledWith(`qq:group:${GROUP_ID}`);
};

describe('BotMessageRouter QQ /approve with real database records', () => {
  beforeEach(async () => {
    await testDb.delete(agentBotProviders);
    await testDb.delete(workspaces);
    await testDb.delete(agents);
    await testDb.delete(users);

    await testDb.insert(users).values({ id: USER_ID });
    await testDb.insert(workspaces).values({
      id: WORKSPACE_ID,
      name: 'QQ approval workspace',
      primaryOwnerId: USER_ID,
      slug: WORKSPACE_ID,
    });
    await testDb.insert(agents).values({ id: AGENT_ID, userId: USER_ID });

    resetBotMessageRouterMocks();
    mockGetServerDB.mockResolvedValue(testDb);
    mockInitWithEnvKey.mockResolvedValue(gateKeeper);
    mockGetBotFeatureAccessState.mockResolvedValue({ allowed: true });
  });

  afterEach(async () => {
    await testDb.delete(agentBotProviders);
    await testDb.delete(workspaces);
    await testDb.delete(agents);
    await testDb.delete(users);
  });

  it('approves a workspace bot group request into groupAllowFrom', async () => {
    await runGroupApproval(WORKSPACE_APP_ID, WORKSPACE_ID);
  });

  it('keeps personal-space bot approval working', async () => {
    await runGroupApproval(PERSONAL_APP_ID);
  });
});
