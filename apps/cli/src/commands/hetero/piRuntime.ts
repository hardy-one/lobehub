import {
  createPiRpcAgentHandle,
  type PiRpcStartupControl,
  preparePiRpcInput,
} from '@lobechat/heterogeneous-agents/rpc';
import type { SpawnAgentHandle, SpawnAgentOptions } from '@lobechat/heterogeneous-agents/spawn';

import { waitForPiBackgroundTasks } from '../../device/piBackgroundTaskWaiter';

interface PiSpawnLifecycle {
  onRawStdout?: (chunk: Buffer) => void;
  onStartupControl?: (control: PiRpcStartupControl) => void;
}

export const createPiSpawnRuntime = async (
  spawnOpts: SpawnAgentOptions,
  lifecycle?: PiSpawnLifecycle,
): Promise<SpawnAgentHandle> => {
  const cwd = spawnOpts.cwd ?? process.cwd();

  return createPiRpcAgentHandle({
    ...(await preparePiRpcInput(spawnOpts.prompt, {
      args: spawnOpts.extraArgs ?? [],
      lobeHubContext: !!spawnOpts.env?.LOBEHUB_TOPIC_ID && spawnOpts.lobeHubCli !== false,
    })),
    commandPath: spawnOpts.command!,
    cwd,
    detached: spawnOpts.detached,
    env: { ...process.env, ...spawnOpts.env },
    operationId: spawnOpts.operationId,
    onRawStdout: lifecycle?.onRawStdout,
    onStartupControl: lifecycle?.onStartupControl,
    resumeSessionId: spawnOpts.resumeSessionId,
    initialThinkingLevel: spawnOpts.initialThinkingLevel,
    uploadImage: spawnOpts.uploadImage,
    waitForBackgroundTasks: (pid, sessionId) => waitForPiBackgroundTasks(cwd, pid, sessionId),
  });
};
