import type * as ChildProcessModule from 'node:child_process';
import { EventEmitter } from 'node:events';

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { printConnectStatus } from './connectStatus';
import {
  buildInstallCommand,
  fetchForkRelease,
  forkReleaseManifestUrl,
  isNewerVersion,
  reportInstalledConnectStatus,
} from './update';

const { execFile, spawn } = vi.hoisted(() => ({ execFile: vi.fn(), spawn: vi.fn() }));
vi.mock('node:child_process', async (original) => ({
  ...(await original<typeof ChildProcessModule>()),
  execFile,
  spawn,
}));
vi.mock('./connectStatus', () => ({ printConnectStatus: vi.fn() }));

describe('isNewerVersion', () => {
  it('compares core versions', () => {
    expect(isNewerVersion('1.2.3', '1.2.2')).toBe(true);
    expect(isNewerVersion('1.2.2', '1.2.3')).toBe(false);
    expect(isNewerVersion('1.2.3', '1.2.3')).toBe(false);
    expect(isNewerVersion('2.0.0', '1.9.9')).toBe(true);
  });

  it('tolerates a leading v and missing segments', () => {
    expect(isNewerVersion('v1.2.0', '1.2.0')).toBe(false);
    expect(isNewerVersion('1.2', '1.2.0')).toBe(false);
    expect(isNewerVersion('1.3', '1.2.9')).toBe(true);
  });

  it('ranks a stable release above a prerelease of the same core', () => {
    expect(isNewerVersion('1.2.3', '1.2.3-beta.1')).toBe(true);
    expect(isNewerVersion('1.2.3-beta.1', '1.2.3')).toBe(false);
    expect(isNewerVersion('1.2.3-beta.2', '1.2.3-beta.1')).toBe(true);
    expect(isNewerVersion('1.2.3-beta.1', '1.2.3-beta.1')).toBe(false);
  });

  it('orders numeric prerelease identifiers numerically, not lexicographically', () => {
    // The bug a raw string compare gets wrong: beta.10 must outrank beta.9.
    expect(isNewerVersion('1.0.0-beta.10', '1.0.0-beta.9')).toBe(true);
    expect(isNewerVersion('1.0.0-beta.9', '1.0.0-beta.10')).toBe(false);
    expect(isNewerVersion('1.0.0-beta.2', '1.0.0-beta.10')).toBe(false);
  });

  it('returns false for an unparseable latest version', () => {
    expect(isNewerVersion('not-a-version', '1.0.0')).toBe(false);
  });

  it('compares CLI 0.1.x versions numerically', () => {
    expect(isNewerVersion('0.1.175', '0.1.170')).toBe(true);
    expect(isNewerVersion('0.1.170', '0.1.175')).toBe(false);
    expect(isNewerVersion('0.1.175', '0.1.175')).toBe(false);
  });
});

describe('buildInstallCommand', () => {
  it('builds the global install command per package manager', () => {
    expect(buildInstallCommand('npm', '@lobehub/cli@1.0.0')).toEqual({
      args: ['install', '-g', '@lobehub/cli@1.0.0'],
      command: 'npm',
    });
    expect(buildInstallCommand('pnpm', '@lobehub/cli@1.0.0')).toEqual({
      args: ['add', '-g', '@lobehub/cli@1.0.0'],
      command: 'pnpm',
    });
    expect(buildInstallCommand('bun', '@lobehub/cli@1.0.0')).toEqual({
      args: ['add', '-g', '@lobehub/cli@1.0.0'],
      command: 'bun',
    });
    expect(buildInstallCommand('yarn', '@lobehub/cli@1.0.0')).toEqual({
      args: ['global', 'add', '@lobehub/cli@1.0.0'],
      command: 'yarn',
    });
  });

  it('passes --allow-remote=all for tarball URLs on npm so npm 12 installs them', () => {
    const url =
      'https://github.com/hardy-one/lobe-release/releases/download/v1/lobehub-cli-1.0.0.tgz';
    expect(buildInstallCommand('npm', url)).toEqual({
      args: ['install', '-g', url, '--allow-remote=all'],
      command: 'npm',
    });
    // Non-npm managers do not take npm's flag.
    expect(buildInstallCommand('pnpm', url).args).not.toContain('--allow-remote=all');
  });
});

describe('reportInstalledConnectStatus', () => {
  let originalArgv: string[];
  const entry = '/global/node_modules/@lobehub/cli/dist/index.js';
  const installedReports = (version: string) =>
    execFile.mockImplementation((_command, _args, _options, callback) =>
      callback(null, `${version}\n`),
    );
  const statusExits = (code: number) =>
    spawn.mockImplementation(() => {
      const child = new EventEmitter();
      queueMicrotask(() => child.emit('close', code));
      return child;
    });

  beforeEach(() => {
    originalArgv = process.argv;
    process.argv = [process.execPath, entry];
  });
  afterEach(() => {
    process.argv = originalArgv;
    vi.clearAllMocks();
  });

  it('lets the newly installed CLI report connectors instead of the updating process', async () => {
    installedReports('2.0.0');
    statusExits(0);

    await reportInstalledConnectStatus('2.0.0');

    expect(execFile).toHaveBeenCalledWith(
      process.execPath,
      [entry, '--version'],
      expect.anything(),
      expect.any(Function),
    );
    expect(spawn).toHaveBeenCalledWith(process.execPath, [entry, 'connect', 'status'], {
      stdio: 'inherit',
    });
    expect(printConnectStatus).not.toHaveBeenCalled();
  });

  it('reports from this process when the entry does not run the installed version', async () => {
    installedReports('1.0.0');

    await reportInstalledConnectStatus('2.0.0');

    expect(spawn).not.toHaveBeenCalled();
    expect(printConnectStatus).toHaveBeenCalledWith({ installedVersion: '2.0.0', verbose: false });
  });

  it('reports from this process when the installed CLI cannot report', async () => {
    installedReports('2.0.0');
    statusExits(1);

    await reportInstalledConnectStatus('2.0.0');

    expect(printConnectStatus).toHaveBeenCalledWith({ installedVersion: '2.0.0', verbose: false });
  });

  it('forwards verbose diagnostics to the installed CLI', async () => {
    installedReports('2.0.0');
    statusExits(0);
    await reportInstalledConnectStatus('2.0.0', true);
    expect(spawn).toHaveBeenCalledWith(
      process.execPath,
      [entry, 'connect', 'status', '--verbose'],
      {
        stdio: 'inherit',
      },
    );
  });
});

describe('fetchForkRelease', () => {
  const manifest = {
    sourceSha: '86f4c3b',
    tag: 'v2.3.13-hardy.43',
    tarball:
      'https://github.com/hardy-one/lobe-release/releases/download/v2.3.13-hardy.43/lobehub-cli-0.1.175.tgz',
    version: '0.1.175',
  };
  const fetchMock = vi.fn();
  const respond = (body: unknown, response: { ok?: boolean; status?: number } = {}) =>
    fetchMock.mockResolvedValue({
      json: async () => body,
      ok: response.ok ?? true,
      status: response.status ?? 200,
    });

  beforeEach(() => {
    fetchMock.mockReset();
    vi.stubGlobal('fetch', fetchMock);
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('requests the latest manifest without caching', async () => {
    respond(manifest);

    await expect(fetchForkRelease()).resolves.toEqual(manifest);

    expect(fetchMock).toHaveBeenCalledWith(
      'https://github.com/hardy-one/lobe-release/releases/latest/download/cli-latest.json',
      expect.objectContaining({
        cache: 'no-store',
        headers: expect.objectContaining({ 'Cache-Control': 'no-cache' }),
      }),
    );
  });

  it('requests the manifest of a specific release tag', async () => {
    respond(manifest);

    await expect(fetchForkRelease('v2.3.13-hardy.43')).resolves.toEqual(manifest);

    expect(fetchMock).toHaveBeenCalledWith(
      'https://github.com/hardy-one/lobe-release/releases/download/v2.3.13-hardy.43/cli-latest.json',
      expect.anything(),
    );
  });

  it('keeps the historical latest tag on the latest manifest', async () => {
    respond(manifest);

    await fetchForkRelease('latest');

    expect(forkReleaseManifestUrl('latest')).toBe(forkReleaseManifestUrl());
    expect(fetchMock).toHaveBeenCalledWith(forkReleaseManifestUrl(), expect.anything());
  });

  it('rejects a failed manifest request', async () => {
    respond({}, { ok: false, status: 404 });

    await expect(fetchForkRelease()).rejects.toThrow('fork release manifest returned status 404');
  });

  it.each([
    ['a missing version', { ...manifest, version: undefined }, 'invalid or missing "version"'],
    [
      'a non-semver version',
      { ...manifest, version: 'not-a-version' },
      'invalid or missing "version"',
    ],
    ['a missing tarball', { ...manifest, tarball: undefined }, 'missing the "tarball"'],
    ['a malformed tarball URL', { ...manifest, tarball: 'not a url' }, 'not a valid URL'],
    [
      'a non-https tarball URL',
      { ...manifest, tarball: 'http://github.com/hardy-one/lobe-release/cli.tgz' },
      'must be an https: URL',
    ],
  ])('rejects %s', async (_label, body, message) => {
    respond(body);

    await expect(fetchForkRelease()).rejects.toThrow(message);
  });
});
