// @vitest-environment node
import { describe, expect, it, vi } from 'vitest';

import type { AgentConfigWithId } from '@/server/services/agent';

import type { RunFacts } from '../../runFacts';
import type { AgentShareGate } from '../../shareGate/types';
import { resolveRunSettings } from '../runSettings';

const agentConfig = (memoryEnabled?: boolean): AgentConfigWithId =>
  ({
    chatConfig: memoryEnabled === undefined ? {} : { memory: { enabled: memoryEnabled } },
  }) as unknown as AgentConfigWithId;

/** `userSettings` answers with one row; a share-visitor turn asks it for the visitor as well. */
const runFacts = (memory: Record<string, unknown> | undefined): RunFacts => ({
  anonymousId: () => 'run-1',
  deviceSystemInfo: vi.fn().mockResolvedValue(undefined),
  invalidateTopic: vi.fn(),
  topic: vi.fn(),
  userPreference: vi.fn().mockResolvedValue({ lab: { enableSelfLearning: true } }),
  userSettings: vi.fn().mockResolvedValue({ general: { timezone: 'Asia/Shanghai' }, memory }),
});

const shareGate = (allowReadMemory: boolean): AgentShareGate =>
  ({
    agentId: 'agent-1',
    canUseDevice: false,
    shareConfig: { allowReadMemory },
    shareId: 'share-1',
    visitorUserId: 'visitor-1',
  }) as unknown as AgentShareGate;

/**
 * `globalMemoryEnabled` is the run's memory gate: it feeds the persona fetch, the expertise
 * injector and — through `loadPersonalityInjectionSnapshot({ memoryEnabled })` — the personality
 * profile. These cases pin the share privacy rule, because a share visitor runs as the creator.
 */
describe('resolveRunSettings', () => {
  it('turns memory off for a share visitor without allowReadMemory', async () => {
    const settings = await resolveRunSettings({
      agentConfig: agentConfig(true),
      runFacts: runFacts({ enabled: true }),
      shareGate: shareGate(false),
    });

    // Even an agent that explicitly enables memory cannot hand the creator's memory to this visitor.
    expect(settings.globalMemoryEnabled).toBe(false);
    expect(settings.enableExpertise).toBe(false);
  });

  it('keeps memory on for a share visitor allowed to read it', async () => {
    const settings = await resolveRunSettings({
      agentConfig: agentConfig(true),
      runFacts: runFacts({ enabled: true }),
      shareGate: shareGate(true),
    });

    expect(settings.globalMemoryEnabled).toBe(true);
  });

  it('turns memory off when the user switched the parent setting off', async () => {
    const settings = await resolveRunSettings({
      agentConfig: agentConfig(),
      runFacts: runFacts({ enabled: false }),
    });

    expect(settings.globalMemoryEnabled).toBe(false);
  });

  it('keeps memory on when the user never touched the parent setting', async () => {
    const settings = await resolveRunSettings({
      agentConfig: agentConfig(),
      runFacts: runFacts(undefined),
    });

    expect(settings.globalMemoryEnabled).toBe(true);
  });
});
