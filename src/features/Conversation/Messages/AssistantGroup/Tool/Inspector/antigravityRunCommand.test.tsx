/**
 * @vitest-environment happy-dom
 */
import { registerBuiltinToolSurfaces } from '@lobechat/builtin-tools/register';
import { getBuiltinRender } from '@lobechat/builtin-tools/renders';
import { cleanup, render } from '@testing-library/react';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import enChat from '../../../../../../../locales/en-US/chat.json';
import enPlugin from '../../../../../../../locales/en-US/plugin.json';
import Inspectors from './index';

// Resolve the copy the way the app does, so the row is asserted on the text a
// person reads instead of on locale keys.
vi.mock('react-i18next', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  useTranslation: (ns?: string) => ({
    i18n: { changeLanguage: vi.fn(), language: 'en-US' },
    t: (key: string, defaultValueOrOptions?: unknown, maybeOptions?: unknown) => {
      if (typeof defaultValueOrOptions === 'string') return defaultValueOrOptions;
      const options =
        (defaultValueOrOptions as { defaultValue?: unknown; ns?: string } | undefined) ??
        (maybeOptions as { defaultValue?: unknown; ns?: string } | undefined);
      const dict: Record<string, string> =
        (options?.ns ?? ns) === 'chat' ? (enChat as Record<string, string>) : (enPlugin as any);
      return dict[key] ?? (options?.defaultValue as string | undefined) ?? key;
    },
  }),
}));

vi.mock('./StatusIndicator', () => ({ default: () => null }));
vi.mock('./ExecutionTime', () => ({ default: () => null }));

const argumentsJson = JSON.stringify({
  CommandLine: 'which ssh && ssh -V && which gh && gh --version',
  WaitMsBeforeAsync: 10000,
  toolSummary: 'Check SSH tools and connectivity',
});

const renderRow = (args: string, isExpanded: boolean) =>
  render(
    <Inspectors
      apiName={'run_command'}
      arguments={args}
      identifier={'antigravity'}
      isExpanded={isExpanded}
      messageId={'msg_1'}
      toolCallId={'call_1'}
    />,
  );

describe('Antigravity run_command tool row', () => {
  beforeAll(() => {
    registerBuiltinToolSurfaces();
  });

  afterEach(cleanup);

  it('shows toolSummary in the collapsed row instead of Run_command', () => {
    const { container } = renderRow(argumentsJson, false);

    expect(container.textContent).toContain('Check SSH tools and connectivity');
    expect(container.textContent).toContain('Run command');
    expect(container.textContent).not.toMatch(/Run_command|run_command/);
  });

  it('keeps toolSummary in the expanded row title', () => {
    const { container } = renderRow(argumentsJson, true);

    expect(container.textContent).toContain('Check SSH tools and connectivity');
    expect(container.textContent).toContain('Run command');
    expect(container.textContent).not.toMatch(/Run_command|run_command/);
  });

  it('falls back to the readable command line when toolSummary is missing', () => {
    const withoutSummary = JSON.stringify({
      CommandLine: 'which ssh',
      WaitMsBeforeAsync: 10000,
    });

    const { container } = renderRow(withoutSummary, false);

    expect(container.textContent).toContain('which ssh');
    expect(container.textContent).toContain('Run command');
    expect(container.textContent).not.toMatch(/Run_command|run_command/);
  });

  it('reads toolSummary while the arguments are still streaming', () => {
    const { container } = render(
      <Inspectors
        isArgumentsStreaming
        apiName={'run_command'}
        arguments={'{"CommandLine":"which ssh","toolSummary":"Check SSH tools and'}
        identifier={'antigravity'}
        messageId={'msg_1'}
        toolCallId={'call_1'}
      />,
    );

    expect(container.textContent).toContain('Check SSH tools and');
    expect(container.textContent).not.toMatch(/Run_command|run_command/);
  });

  it('renders the CommandLine shell command and its output in the expanded body', () => {
    const Render = getBuiltinRender('antigravity', 'run_command');
    expect(Render).toBeDefined();
    if (!Render) throw new Error('antigravity/run_command render is not registered');

    const { container } = render(
      <Render
        apiName={'run_command'}
        args={JSON.parse(argumentsJson)}
        content={'/usr/bin/ssh\nOpenSSH_9.6p1 Ubuntu-3ubuntu13.5'}
        identifier={'antigravity'}
        messageId={'msg_1'}
        toolCallId={'call_1'}
      />,
    );

    expect(container.textContent).toContain('which ssh && ssh -V && which gh && gh --version');
    expect(container.textContent).toContain('/usr/bin/ssh');
    expect(container.textContent).toContain('OpenSSH_9.6p1');
  });
});
