import { expect, it } from 'vitest';

import type { HeterogeneousProviderConfig } from './agencyConfig';
import { buildHeteroExecArgs, buildHeteroSpawnArgs } from './agencyConfig';

it('forwards Pi native args and its model, leaving the thinking level to the session', () => {
  const provider = {
    args: ['--offline'],
    effort: 'high',
    model: 'anthropic/claude-sonnet-4-5',
    type: 'pi',
  } satisfies HeterogeneousProviderConfig;

  expect(buildHeteroSpawnArgs(provider)).toEqual([
    '--offline',
    '--model',
    'anthropic/claude-sonnet-4-5',
  ]);
  expect(buildHeteroExecArgs(provider)).toEqual([
    '--agent-arg=--offline',
    '--model',
    'anthropic/claude-sonnet-4-5',
    '--effort',
    'high',
  ]);
});

it('still carries the persisted Pi level when native args set one', () => {
  const provider = {
    args: ['--thinking', 'max'],
    effort: 'low',
    model: 'anthropic/claude-sonnet-4-5',
    type: 'pi',
  } satisfies HeterogeneousProviderConfig;

  expect(buildHeteroSpawnArgs(provider)).toEqual([
    '--thinking',
    'max',
    '--model',
    'anthropic/claude-sonnet-4-5',
  ]);
  expect(buildHeteroExecArgs(provider)).toEqual([
    '--agent-arg=--thinking',
    '--agent-arg=max',
    '--model',
    'anthropic/claude-sonnet-4-5',
    '--effort',
    'low',
  ]);
});
