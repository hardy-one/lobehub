import type { UpdateChannel } from '@lobechat/electron-client-ipc';

export const isUpdateChannelDisabled = (
  channel: UpdateChannel,
  buildChannel: string | undefined,
  isMacOS: boolean,
) => {
  if (!isMacOS || !buildChannel) return false;

  if (buildChannel === 'HARDY') return channel !== 'HARDY';
  return channel === 'HARDY';
};
