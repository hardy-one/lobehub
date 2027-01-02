/**
 * @vitest-environment happy-dom
 */
import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import AntigravityRunCommandInspector from './RunCommandInspector';
import { normalizeAntigravityRunCommandArgs } from './utils';

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string) => (key === 'builtins.antigravity.apiName.run_command' ? 'Run command' : key),
  }),
}));

const args = {
  CommandLine: 'which ssh && ssh -V && which gh && gh --version',
  WaitMsBeforeAsync: 10000,
  toolSummary: 'Check SSH tools and connectivity',
};

describe('Antigravity run_command surfaces', () => {
  afterEach(cleanup);

  it('normalizes CommandLine / toolSummary to the shared run-command args', () => {
    expect(normalizeAntigravityRunCommandArgs(args)).toEqual({
      command: 'which ssh && ssh -V && which gh && gh --version',
      description: 'Check SSH tools and connectivity',
    });
    // A blank summary falls back to the command line.
    expect(
      normalizeAntigravityRunCommandArgs({ CommandLine: 'ls -la', toolSummary: '  ' }),
    ).toEqual({ command: 'ls -la', description: undefined });
    // The lowercase `command` / `description` shape still works.
    expect(normalizeAntigravityRunCommandArgs({ command: 'ls -la' })).toEqual({
      command: 'ls -la',
      description: undefined,
    });
  });

  it('shows the toolSummary as the row subject, never the raw api name', () => {
    const { container } = render(
      <AntigravityRunCommandInspector apiName="run_command" args={args} identifier="antigravity" />,
    );

    expect(screen.getByText('Run command')).toBeTruthy();
    expect(screen.getByText('Check SSH tools and connectivity')).toBeTruthy();
    expect(container.textContent).not.toMatch(/Run_command|run_command/);
  });

  it('falls back to the readable command when toolSummary is missing or empty', () => {
    const { container } = render(
      <AntigravityRunCommandInspector
        apiName="run_command"
        args={{ CommandLine: 'ls -la', WaitMsBeforeAsync: 10000 }}
        identifier="antigravity"
      />,
    );

    expect(screen.getByText('ls -la')).toBeTruthy();
    expect(container.textContent).not.toMatch(/Run_command|run_command/);
  });

  it('maps streaming partialArgs the same way', () => {
    render(
      <AntigravityRunCommandInspector
        isArgumentsStreaming
        apiName="run_command"
        args={{}}
        identifier="antigravity"
        partialArgs={{ CommandLine: 'which ssh', toolSummary: 'Check SSH tools and connectivity' }}
      />,
    );

    expect(screen.getByText('Check SSH tools and connectivity')).toBeTruthy();
  });
});
