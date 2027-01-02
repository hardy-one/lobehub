import { execFile, spawn } from 'node:child_process';
import { realpathSync } from 'node:fs';

import type { Command } from 'commander';
import pc from 'picocolors';
import semver from 'semver';

import { CLI_DISPLAY_NAME } from '../constants/identity';
// Pull package metadata from the shared `src/pkg.ts` module (resolved at the
// bundled entry's depth) rather than a local `require('../../package.json')`,
// which would point outside the package once bundled into dist/index.js.
import { cliVersion } from '../pkg';
import {
  desktopCliOtaRoot,
  readDesktopCliCheck,
  requestDesktopCliCheck,
} from '../utils/desktopCliOta';
import { log } from '../utils/logger';
import { printConnectStatus } from './connectStatus';

export type PackageManager = 'npm' | 'pnpm' | 'yarn' | 'bun';

const PACKAGE_MANAGERS: PackageManager[] = ['npm', 'pnpm', 'yarn', 'bun'];

interface UpdateOptions {
  check?: boolean;
  packageManager?: PackageManager;
  tag?: string;
  verbose?: boolean;
}

/**
 * Detect which package manager installed the CLI so we run the matching global
 * upgrade command. We first trust an explicit `npm_config_user_agent` (set when
 * invoked through a package-manager script) and otherwise infer from the path of
 * the running binary. Falls back to npm.
 */
export function detectPackageManager(): PackageManager {
  const ua = process.env.npm_config_user_agent;
  if (ua) {
    if (ua.startsWith('pnpm')) return 'pnpm';
    if (ua.startsWith('yarn')) return 'yarn';
    if (ua.startsWith('bun')) return 'bun';
    if (ua.startsWith('npm')) return 'npm';
  }

  try {
    const binPath = realpathSync(process.argv[1] ?? '').replaceAll('\\', '/');
    if (binPath.includes('/pnpm/')) return 'pnpm';
    if (binPath.includes('/.bun/') || binPath.includes('/bun/')) return 'bun';
    if (binPath.includes('/yarn/') || binPath.includes('/.yarn/')) return 'yarn';
  } catch {
    // ignore – fall back to npm
  }

  return 'npm';
}

/** Build the global-install command for the detected package manager. */
export function buildInstallCommand(
  pm: PackageManager,
  spec: string,
): { args: string[]; command: string } {
  switch (pm) {
    case 'pnpm': {
      return { args: ['add', '-g', spec], command: 'pnpm' };
    }
    case 'yarn': {
      return { args: ['global', 'add', spec], command: 'yarn' };
    }
    case 'bun': {
      return { args: ['add', '-g', spec], command: 'bun' };
    }
    default: {
      // npm 12 blocks remote tarball URLs unless allow-remote=all is set; pass it per
      // invocation rather than changing the user's npm config. Package specs like
      // `@lobehub/cli@1.2.3` are registry packages and do not need it.
      const args = /^https?:\/\//i.test(spec)
        ? ['install', '-g', spec, '--allow-remote=all']
        : ['install', '-g', spec];
      return { args, command: 'npm' };
    }
  }
}

/**
 * Whether `latest` is a newer version than `current`. Delegates to `semver` so
 * prerelease identifiers order correctly (e.g. `1.0.0-beta.10` > `1.0.0-beta.9`,
 * which a lexicographic compare gets wrong). Tolerates a leading `v` and missing
 * segments via coercion; an unparseable `latest` is treated as "not newer".
 */
export function isNewerVersion(latest: string, current: string): boolean {
  const latestParsed = semver.coerce(latest, { includePrerelease: true }) ?? semver.parse(latest);
  const currentParsed =
    semver.coerce(current, { includePrerelease: true }) ?? semver.parse(current);
  if (!latestParsed || !currentParsed) return false;
  return semver.gt(latestParsed, currentParsed);
}

/** Published version behind an npm dist-tag. Used by cloud-managed devices only. */
export async function fetchLatestVersion(name: string, tag: string): Promise<string> {
  const url = `https://registry.npmjs.org/${name}/${encodeURIComponent(tag)}`;
  const res = await fetch(url, { headers: { accept: 'application/json' } });

  if (!res.ok) {
    throw new Error(`npm registry returned status ${res.status} for tag "${tag}"`);
  }

  const data = (await res.json()) as { version?: string };
  if (!data.version) {
    throw new Error('npm registry response is missing the "version" field');
  }

  return data.version;
}

const FORK_RELEASE_BASE_URL = 'https://github.com/hardy-one/lobe-release/releases';

export interface ForkRelease {
  sourceSha?: string;
  tag: string;
  tarball: string;
  version: string;
}

/** Manifest URL for the latest fork release, or for a specific release tag. */
export function forkReleaseManifestUrl(tag?: string): string {
  return tag && tag !== 'latest'
    ? `${FORK_RELEASE_BASE_URL}/download/${encodeURIComponent(tag)}/cli-latest.json`
    : `${FORK_RELEASE_BASE_URL}/latest/download/cli-latest.json`;
}

/**
 * Fetch the CLI release manifest published by the fork's release workflow.
 * Self-managed devices use this instead of npm; cloud-managed devices keep
 * using `fetchLatestVersion`.
 */
export async function fetchForkRelease(tag?: string): Promise<ForkRelease> {
  const url = forkReleaseManifestUrl(tag);
  const res = await fetch(url, {
    cache: 'no-store',
    headers: { 'accept': 'application/json', 'Cache-Control': 'no-cache' },
  });

  if (!res.ok) {
    throw new Error(`fork release manifest returned status ${res.status} for ${url}`);
  }

  const data = (await res.json()) as Partial<ForkRelease>;
  if (!data.version || !semver.valid(data.version)) {
    throw new Error('fork release manifest has an invalid or missing "version" field');
  }
  if (!data.tarball) {
    throw new Error('fork release manifest is missing the "tarball" field');
  }
  let tarball: URL;
  try {
    tarball = new URL(data.tarball);
  } catch {
    throw new Error('fork release manifest "tarball" is not a valid URL');
  }
  if (tarball.protocol !== 'https:') {
    throw new Error('fork release manifest "tarball" must be an https: URL');
  }

  return {
    sourceSha: data.sourceSha,
    tag: data.tag ?? tag ?? data.version,
    tarball: data.tarball,
    version: data.version,
  };
}

function runInstall(command: string, args: string[]): Promise<void> {
  return new Promise((resolve, reject) => {
    const child = spawn(command, args, {
      shell: process.platform === 'win32',
      stdio: 'inherit',
    });

    child.on('error', reject);
    child.on('close', (code) => {
      if (code === 0) resolve();
      else reject(new Error(`${command} exited with code ${code ?? 'null'}`));
    });
  });
}

function runEntry(args: string[]): Promise<void> {
  return new Promise((resolve, reject) => {
    // The Node binary and entry path are passed as argv, never through a shell.
    const child = spawn(process.execPath, [process.argv[1], ...args], { stdio: 'inherit' });
    child.on('error', reject);
    child.on('close', (code) =>
      code === 0 ? resolve() : reject(new Error(`exited with code ${code ?? 'null'}`)),
    );
  });
}

/**
 * Let the CLI that was just installed report the connectors, so the user sees the new
 * version's detection rather than the code running this update. Report from this process
 * when the entry no longer runs the installed version (a versioned pnpm path, for example).
 */
export async function reportInstalledConnectStatus(installedVersion: string, verbose = false) {
  try {
    const stdout = await new Promise<string>((resolve, reject) => {
      execFile(
        process.execPath,
        [process.argv[1], '--version'],
        { encoding: 'utf8', timeout: 30_000 },
        (error, output) => (error ? reject(error) : resolve(output)),
      );
    });
    if (stdout.trim() === installedVersion) {
      await runEntry(['connect', 'status', ...(verbose ? ['--verbose'] : [])]);
      return;
    }
  } catch (error) {
    log.debug(`Installed CLI report unavailable: ${(error as Error).message}`);
  }
  await printConnectStatus({ installedVersion, verbose });
}

/**
 * The CLI the desktop app embeds is installed and updated by the app, so `lh update` asks the
 * running app to check now instead of installing from npm over it.
 */
async function updateEmbeddedCli(otaRoot: string, options: UpdateOptions) {
  log.info(`Current version: ${pc.bold(cliVersion)} ${pc.dim('(bundled with LobeHub Desktop)')}`);
  if (options.check) {
    const last = readDesktopCliCheck(otaRoot);
    log.info(
      last
        ? `LobeHub Desktop last checked ${new Date(last.at).toLocaleString()}: ${last.outcome}${last.remoteVersion ? ` (${last.remoteVersion})` : ''}.`
        : 'LobeHub Desktop has not checked for a CLI update yet.',
    );
    log.info(`The app keeps this CLI up to date. Run ${pc.cyan('lh update')} to check now.`);
    return;
  }

  log.info('Asking LobeHub Desktop to check for a CLI update…');
  const check = await requestDesktopCliCheck(otaRoot);
  if (!check) {
    log.error(
      'LobeHub Desktop did not answer. Open the app: it checks for CLI updates while it runs.',
    );
    process.exit(1);
    return;
  }
  if (check.outcome === 'failed') {
    log.error(`Update failed: ${check.error ?? 'unknown error'}`);
    process.exit(1);
    return;
  }
  if (check.outcome === 'updated' && check.active) {
    log.info(pc.green(`CLI updated: ${cliVersion} → ${check.active}. New lh calls use it.`));
    log.info(
      'Running connectors were not restarted. Their version and connection are shown below; the update takes effect for each connector after it restarts.',
    );
    await reportInstalledConnectStatus(check.active, options.verbose);
    return;
  }
  if (check.active && isNewerVersion(check.active, cliVersion)) {
    log.info(pc.green(`New lh calls already use ${check.active}.`));
  } else if (check.outcome === 'up-to-date') {
    log.info(pc.green('Installed CLI is already on the latest version.'));
  } else {
    log.info(`No update applied (${check.outcome}).`);
  }
  await printConnectStatus({ verbose: options.verbose });
}

export function registerUpdateCommand(program: Command) {
  program
    .command('update')
    .description(`Update the ${CLI_DISPLAY_NAME} to the latest published version`)
    .option('--check', 'Only check for a newer version without installing')
    .option('-v, --verbose', 'Include connector details and installation paths')
    .option('--tag <tag>', 'Fork GitHub Release tag to update to (defaults to the latest release)')
    .option(
      '--package-manager <pm>',
      `Force a package manager (${PACKAGE_MANAGERS.join(', ')}) instead of auto-detecting`,
    )
    .action(async (options: UpdateOptions) => {
      if (options.packageManager && !PACKAGE_MANAGERS.includes(options.packageManager)) {
        log.error(
          `Unsupported package manager "${options.packageManager}". Use one of: ${PACKAGE_MANAGERS.join(', ')}.`,
        );
        process.exit(1);
        return;
      }

      const embeddedRoot = desktopCliOtaRoot();
      if (embeddedRoot) {
        await updateEmbeddedCli(embeddedRoot, options);
        return;
      }

      const current = cliVersion;
      const tag = options.tag?.trim() || undefined;

      log.info(`Current version: ${pc.bold(current)}`);

      let release: ForkRelease;
      try {
        release = await fetchForkRelease(tag);
      } catch (error) {
        log.error(`Unable to check for updates: ${(error as Error).message}`);
        process.exit(1);
        return;
      }

      const latest = release.version;
      log.info(`Latest version:  ${pc.bold(latest)} ${pc.dim(`(${release.tag})`)}`);

      if (!isNewerVersion(latest, current)) {
        log.info(pc.green('Installed CLI is already on the latest version.'));
        await printConnectStatus({ verbose: options.verbose });
        return;
      }

      if (options.check) {
        await printConnectStatus({ verbose: options.verbose });
        log.info(
          `Update available: ${current} → ${pc.green(latest)}. Run ${pc.cyan('lh update')} to upgrade.`,
        );
        return;
      }

      const pm = options.packageManager || detectPackageManager();
      const spec = release.tarball;
      const { args, command } = buildInstallCommand(pm, spec);

      log.info(`Upgrading via ${pc.bold(pm)}: ${pc.dim([command, ...args].join(' '))}`);

      try {
        await runInstall(command, args);
      } catch (error) {
        log.error(`Update failed: ${(error as Error).message}`);
        log.error(`You can upgrade manually: ${[command, ...args].join(' ')}`);
        process.exit(1);
        return;
      }
      log.info(pc.green(`CLI installation updated: ${current} → ${latest}.`));
      log.info(
        'Running connectors were not restarted. Their version and connection are shown below; the update takes effect for each connector after it restarts.',
      );
      await reportInstalledConnectStatus(latest, options.verbose);
    });
}
