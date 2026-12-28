import { describe, expect, it } from 'vitest';

import { resolveAgentTaskModelSnapshot } from './agentTaskModelSnapshot';

describe('resolveAgentTaskModelSnapshot', () => {
  it('keeps the wrapper pair for a regular Agent', () => {
    expect(
      resolveAgentTaskModelSnapshot({
        agencyConfig: {},
        model: 'gpt-5.5',
        provider: 'openai',
      }),
    ).toEqual({
      snapshot: { model: 'gpt-5.5', provider: 'openai' },
    });
  });

  it.each(['codex', 'pi'] as const)('uses the %s default instead of the wrapper model', (type) => {
    expect(
      resolveAgentTaskModelSnapshot({
        agencyConfig: {
          heterogeneousProvider: { model: 'default', type },
        },
        model: 'deepseek-flash',
        provider: type,
      }),
    ).toEqual({
      modelOverrideProvider: type,
      snapshot: { model: 'default', provider: type },
    });
  });

  it('uses a specific heterogeneous model', () => {
    expect(
      resolveAgentTaskModelSnapshot({
        agencyConfig: {
          heterogeneousProvider: { model: 'gpt-5.5', type: 'codex' },
        },
        model: 'deepseek-flash',
        provider: 'codex',
      }),
    ).toEqual({
      modelOverrideProvider: 'codex',
      snapshot: { model: 'gpt-5.5', provider: 'codex' },
    });
  });

  it('uses a personal API binding', () => {
    expect(
      resolveAgentTaskModelSnapshot({
        agencyConfig: {
          heterogeneousProvider: {
            apiConfig: { model: 'gpt-5.5', providerId: 'openai-personal' },
            authMode: 'api',
            type: 'codex',
          },
        },
        model: 'deepseek-flash',
        provider: 'codex',
      }),
    ).toEqual({
      modelOverrideProvider: 'openai-personal',
      snapshot: { model: 'gpt-5.5', provider: 'openai-personal' },
    });
  });

  it.each([
    { authMode: 'api', type: 'codex' } as const,
    {
      apiConfig: { model: 'gpt-5.5', source: 'server-default' },
      authMode: 'api',
      type: 'codex',
    } as const,
  ])('leaves unavailable API bindings unset (%j)', (heterogeneousProvider) => {
    expect(
      resolveAgentTaskModelSnapshot({
        agencyConfig: { heterogeneousProvider },
        model: 'deepseek-flash',
        provider: 'codex',
      }),
    ).toEqual({
      modelOverrideProvider: null,
      snapshot: null,
    });
  });
});
