import { createMediaFileRef } from '@lobechat/const/mediaRef';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { ToolExecutionContext } from '../../types';

const mockToolsEnv = vi.hoisted(() => ({
  MULTIMODAL_UNDERSTANDING_IMAGE_FORMATS: ['image/png', 'image/jpeg'],
  MULTIMODAL_UNDERSTANDING_MODEL: undefined as string | undefined,
  MULTIMODAL_UNDERSTANDING_PROVIDER: undefined as string | undefined,
}));
const mockMessageModelQueryByIds = vi.hoisted(() => vi.fn());
const mockChat = vi.hoisted(() => vi.fn());
const mockConsumeStreamUntilDone = vi.hoisted(() => vi.fn());
const mockBuiltinModels = vi.hoisted(() => [
  {
    abilities: { audio: true, video: true, vision: true },
    id: 'vision-model',
    providerId: 'test-provider',
  },
  {
    abilities: { audio: true, video: false, vision: true },
    id: 'image-only-model',
    providerId: 'test-provider',
  },
  {
    abilities: { audio: false, video: true, vision: true },
    id: 'no-audio-model',
    providerId: 'test-provider',
  },
]);

vi.mock('@/envs/tools', () => ({
  toolsEnv: mockToolsEnv,
}));

vi.mock('@/database/models/message', () => ({
  MessageModel: vi.fn().mockImplementation(function () {
    return {
      query: vi.fn().mockResolvedValue([]),
      queryByIds: (...args: any[]) => mockMessageModelQueryByIds(...args),
    };
  }),
}));

vi.mock('@/server/services/file', () => ({
  FileService: vi.fn().mockImplementation(function () {
    return {
      getFullFileUrl: (path: string | null) => Promise.resolve(path || ''),
    };
  }),
}));

vi.mock('@/server/modules/ModelRuntime', () => ({
  initModelRuntimeFromDB: async () => ({ chat: mockChat }),
}));

vi.mock('@lobechat/model-runtime', () => ({
  consumeStreamUntilDone: (...args: any[]) => mockConsumeStreamUntilDone(...args),
}));

vi.mock('@/business/client/model-bank/loadModels', () => ({
  loadModels: vi.fn().mockResolvedValue(mockBuiltinModels),
}));

vi.mock('model-bank', () => ({
  LOBE_DEFAULT_MODEL_LIST: mockBuiltinModels,
}));

const { lobeAgentRuntime } = await import('../lobeAgent');

const context: ToolExecutionContext = {
  messageId: 'msg-1',
  serverDB: {} as any,
  toolManifestMap: {},
  userId: 'user-1',
};

describe('analyzeMedia model abilities', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockToolsEnv.MULTIMODAL_UNDERSTANDING_MODEL = 'vision-model';
    mockToolsEnv.MULTIMODAL_UNDERSTANDING_PROVIDER = 'test-provider';
    mockMessageModelQueryByIds.mockResolvedValue([]);
    mockChat.mockImplementation(async (_payload, options) => {
      options?.callback?.onText?.('media answer');
      options?.callback?.onCompletion?.({ usage: { totalTokens: 12 } });
      return new Response('ok');
    });
    mockConsumeStreamUntilDone.mockResolvedValue(undefined);
  });

  it('should resolve audio refs and send audio content to the multimodal model', async () => {
    mockMessageModelQueryByIds.mockResolvedValue([
      {
        audioList: [
          { alt: 'recording.mp3', id: 'file-audio', url: 'https://example.com/recording.mp3' },
        ],
        id: 'msg-1',
        role: 'user',
      },
    ]);
    const runtime = lobeAgentRuntime.factory(context);
    const stableAudioRef = createMediaFileRef({ index: 0, messageId: 'msg-1', type: 'audio' });

    const result = await runtime.analyzeMedia({
      question: 'what is said in the audio?',
      refs: [stableAudioRef],
    });

    expect(result.success).toBe(true);
    expect(result.state).toMatchObject({
      files: [{ id: 'file-audio', name: 'recording.mp3', ref: stableAudioRef, type: 'audio' }],
    });
    expect(mockChat).toHaveBeenCalledWith(
      expect.objectContaining({
        messages: [
          expect.objectContaining({
            content: [
              expect.objectContaining({ type: 'text' }),
              expect.objectContaining({
                audio_url: { url: 'https://example.com/recording.mp3' },
                type: 'audio_url',
              }),
            ],
          }),
        ],
      }),
      expect.anything(),
    );
  });

  it('should reject audio files when the configured model lacks audio support', async () => {
    mockToolsEnv.MULTIMODAL_UNDERSTANDING_MODEL = 'no-audio-model';
    mockMessageModelQueryByIds.mockResolvedValue([
      {
        audioList: [
          { alt: 'recording.mp3', id: 'file-audio', url: 'https://example.com/recording.mp3' },
        ],
        id: 'msg-1',
        role: 'user',
      },
    ]);
    const runtime = lobeAgentRuntime.factory(context);
    const stableAudioRef = createMediaFileRef({ index: 0, messageId: 'msg-1', type: 'audio' });

    const result = await runtime.analyzeMedia({
      question: 'what is said in the audio?',
      refs: [stableAudioRef],
    });

    expect(result).toMatchObject({
      error: { code: 'MULTIMODAL_MODEL_AUDIO_UNSUPPORTED' },
      success: false,
    });
    expect(mockChat).not.toHaveBeenCalled();
  });

  it('should reject audio files when the configured model audio ability is unknown', async () => {
    mockToolsEnv.MULTIMODAL_UNDERSTANDING_MODEL = 'unresolved-audio-model';
    mockMessageModelQueryByIds.mockResolvedValue([
      {
        audioList: [
          { alt: 'recording.mp3', id: 'file-audio', url: 'https://example.com/recording.mp3' },
        ],
        id: 'msg-1',
        role: 'user',
      },
    ]);
    const runtime = lobeAgentRuntime.factory(context);
    const stableAudioRef = createMediaFileRef({ index: 0, messageId: 'msg-1', type: 'audio' });

    const result = await runtime.analyzeMedia({
      question: 'what is said in the audio?',
      refs: [stableAudioRef],
    });

    expect(result).toMatchObject({
      content: expect.stringContaining('does not have confirmed audio support'),
      error: { code: 'MULTIMODAL_MODEL_AUDIO_UNSUPPORTED' },
      success: false,
    });
    expect(result.content).toContain('Use ASR');
    expect(result.content).toContain('MULTIMODAL_UNDERSTANDING_MODEL');
    expect(mockChat).not.toHaveBeenCalled();
  });

  it('should reject video files when the configured model lacks video support', async () => {
    mockToolsEnv.MULTIMODAL_UNDERSTANDING_MODEL = 'image-only-model';
    mockMessageModelQueryByIds.mockResolvedValue([
      {
        id: 'msg-1',
        role: 'user',
        videoList: [{ alt: 'video.mp4', id: 'file-video', url: 'https://example.com/video.mp4' }],
      },
    ]);
    const runtime = lobeAgentRuntime.factory(context);
    const stableVideoRef = createMediaFileRef({ index: 0, messageId: 'msg-1', type: 'video' });

    const result = await runtime.analyzeMedia({
      refs: [stableVideoRef],
      question: 'what is in the video?',
    });

    expect(result).toMatchObject({
      error: { code: 'MULTIMODAL_MODEL_VIDEO_UNSUPPORTED' },
      success: false,
    });
    expect(mockChat).not.toHaveBeenCalled();
  });
});
