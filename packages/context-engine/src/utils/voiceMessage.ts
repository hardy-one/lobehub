import type { ChatAudioItem } from '@lobechat/types';

/**
 * A transcribed voice turn keeps its recording for playback only: the transcript is already
 * the message text. Everything that mirrors what the model receives — request content and
 * token accounting alike — must read the audio list through here, or the recording is
 * described and budgeted a second time.
 *
 * Only the recording that was transcribed is dropped. A message can carry other audio
 * attachments beside it, and those the model has not heard yet.
 */
export const getModelVisibleAudioList = (message: {
  audioList?: ChatAudioItem[];
  metadata?: { voiceMessage?: { fileId?: string; transcribed?: boolean } } | null;
}): ChatAudioItem[] => {
  const audioList = message.audioList ?? [];
  const voice = message.metadata?.voiceMessage;
  if (!voice?.transcribed) return audioList;

  // Rows written before the recording's id was kept carry nothing else in their audio list.
  if (!voice.fileId) return [];

  return audioList.filter((audio) => audio.id !== voice.fileId);
};
