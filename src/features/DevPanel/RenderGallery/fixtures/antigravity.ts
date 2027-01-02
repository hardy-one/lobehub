'use client';

import { defineFixtures, single } from './_helpers';

const output = `/usr/bin/ssh
OpenSSH_9.6p1 Ubuntu-3ubuntu13.5, OpenSSL 3.0.13 30 Jan 2024
/usr/bin/gh
gh version 2.65.0 (2025-01-06)`;

// Antigravity parks the raw ACP `tool_call_update` in pluginState, whose
// `content` is a content-block array rather than the plain strings lobe tools
// report.
const acpToolState = (kind: string, text: string) => ({
  content: [{ content: { text, type: 'text' }, type: 'content' }],
  kind,
  status: 'completed',
});

export default defineFixtures({
  identifier: 'antigravity',
  meta: {
    description:
      'Antigravity CLI (ACP) tool previews. `run_command` reports its shell line as `CommandLine` and the step summary as `toolSummary`.',
    title: 'Antigravity',
  },
  apiList: [{ description: 'Run a shell command.', name: 'run_command' }],
  fixtures: {
    run_command: single({
      args: {
        CommandLine: 'which ssh && ssh -V && which gh && gh --version',
        WaitMsBeforeAsync: 10000,
        toolSummary: 'Check SSH tools and connectivity',
      },
      content: output,
      pluginState: acpToolState('execute', output),
    }),
  },
});
