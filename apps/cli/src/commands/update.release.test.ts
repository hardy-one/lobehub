import type * as ChildProcessModule from 'node:child_process';
import { EventEmitter } from 'node:events';

import { Command } from 'commander';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { log } from '../utils/logger';
import { registerUpdateCommand } from './update';

const pkg = vi.hoisted(() => ({ cliVersion: '0.1.170' }));
const status = vi.hoisted(() => ({ printConnectStatus: vi.fn() }));
const child = vi.hoisted(() => ({ execFile: vi.fn(), spawn: vi.fn() }));

vi.mock('../pkg', () => ({
  cliPackageName: '@lobehub/cli',
  get cliVersion() {
    return pkg.cliVersion;
  },
}));
vi.mock('./connectStatus', () => status);
vi.mock('../utils/desktopCliOta', () => ({
  desktopCliOtaRoot: () => undefined,
  readDesktopCliCheck: vi.fn(),
  requestDesktopCliCheck: vi.fn(),
}));
vi.mock('node:child_process', async (importOriginal) => ({
  ...(await importOriginal<typeof ChildProcessModule>()),
  execFile: child.execFile,
  spawn: child.spawn,
}));

const release = {
  sourceSha: '86f4c3b',
  tag: 'v2.3.13-hardy.43',
  tarball:
    'https://github.com/hardy-one/lobe-release/releases/download/v2.3.13-hardy.43/lobehub-cli-0.1.175.tgz',
  version: '0.1.175',
};

const run = (...args: string[]) => {
  const program = new Command().exitOverride();
  registerUpdateCommand(program);
  return program.parseAsync(['node', 'lh', 'update', ...args]);
};

describe('lh update from the fork release manifest', () => {
  let info: ReturnType<typeof vi.spyOn>;
  let fetchMock: ReturnType<typeof vi.fn>;

  beforeEach(() => {
    pkg.cliVersion = '0.1.170';
    info = vi.spyOn(log, 'info').mockImplementation(() => {});
    vi.spyOn(log, 'error').mockImplementation(() => {});
    vi.spyOn(log, 'debug').mockImplementation(() => {});
    child.execFile.mockImplementation((_command, _args, _options, callback) =>
      callback(new Error('no entry')),
    );
    child.spawn.mockImplementation(() => {
      const proc = new EventEmitter();
      queueMicrotask(() => proc.emit('close', 0));
      return proc;
    });
    fetchMock = vi.fn().mockResolvedValue({
      json: async () => release,
      ok: true,
      status: 200,
    });
    vi.stubGlobal('fetch', fetchMock);
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    child.execFile.mockReset();
    child.spawn.mockReset();
  });

  it('checks the latest manifest and installs its tarball URL', async () => {
    await run('--package-manager', 'npm');

    expect(fetchMock).toHaveBeenCalledWith(
      'https://github.com/hardy-one/lobe-release/releases/latest/download/cli-latest.json',
      expect.objectContaining({
        cache: 'no-store',
        headers: expect.objectContaining({ 'Cache-Control': 'no-cache' }),
      }),
    );
    expect(child.spawn).toHaveBeenCalledTimes(1);
    expect(child.spawn.mock.calls[0]?.slice(0, 2)).toEqual([
      'npm',
      ['install', '-g', release.tarball, '--allow-remote=all'],
    ]);
    // The CLI version (0.1.175) differs from the desktop release tag.
    expect(child.spawn.mock.calls[0]?.[1]?.join(' ')).not.toContain('v0.1.175');
    expect(child.spawn.mock.calls[0]?.[1]?.join(' ')).not.toContain('@lobehub/cli@');
  });

  it('only checks the manifest with --check', async () => {
    await run('--check');

    expect(fetchMock).toHaveBeenCalledWith(
      'https://github.com/hardy-one/lobe-release/releases/latest/download/cli-latest.json',
      expect.anything(),
    );
    expect(child.spawn).not.toHaveBeenCalled();
    expect(info.mock.calls.flat().join('\n')).toContain('Update available: 0.1.170 → 0.1.175');
  });

  it('reads the manifest for an explicit release tag and installs its tarball URL', async () => {
    await run('--tag', 'v2.3.13-hardy.43', '--package-manager', 'npm');

    expect(fetchMock).toHaveBeenCalledWith(
      'https://github.com/hardy-one/lobe-release/releases/download/v2.3.13-hardy.43/cli-latest.json',
      expect.anything(),
    );
    expect(child.spawn.mock.calls[0]?.slice(0, 2)).toEqual([
      'npm',
      ['install', '-g', release.tarball, '--allow-remote=all'],
    ]);
  });

  it('treats --tag latest as the latest release manifest', async () => {
    await run('--tag', 'latest', '--check');

    expect(fetchMock).toHaveBeenCalledWith(
      'https://github.com/hardy-one/lobe-release/releases/latest/download/cli-latest.json',
      expect.anything(),
    );
  });

  it('does not install when the installed CLI is already current', async () => {
    pkg.cliVersion = '0.1.175';
    await run('--package-manager', 'npm');

    expect(child.spawn).not.toHaveBeenCalled();
    expect(info.mock.calls.flat().join('\n')).toContain('already on the latest version');
  });
});
