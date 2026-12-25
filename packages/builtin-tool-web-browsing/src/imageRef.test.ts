import { createMediaFileRef } from '@lobechat/const/mediaRef';
import { describe, expect, it } from 'vitest';

import { buildImageRefCandidates, matchImageRef, resolveCurrentUserMessageId } from './imageRef';

const messages = [
  {
    id: 'msg_current',
    imageList: [{ alt: 'current', id: 'file_1', url: 'https://example.com/current.png' }],
    role: 'user',
  },
  {
    id: 'msg_older',
    imageList: [{ alt: 'older', id: 'file_2', url: 'https://example.com/older.png' }],
    role: 'user',
  },
];

describe('image refs', () => {
  it('matches an exact full ref from any message', () => {
    const ref = createMediaFileRef({ index: 0, messageId: 'msg_older', type: 'image' });

    expect(matchImageRef({ currentMessageId: 'msg_current', messages, ref })?.item.id).toBe(
      'file_2',
    );
  });

  it('allows local refs only for the current user message', () => {
    expect(
      matchImageRef({ currentMessageId: 'msg_current', messages, ref: 'image_1' })?.item.id,
    ).toBe('file_1');
    expect(
      matchImageRef({ currentMessageId: 'msg_older', messages, ref: 'image_1' })?.item.id,
    ).toBe('file_2');
    expect(matchImageRef({ currentMessageId: 'msg_missing', messages, ref: 'image_1' })).toBe(
      undefined,
    );
  });

  it('lists unique full refs for resolver error messages', () => {
    expect(buildImageRefCandidates(messages).map((candidate) => candidate.ref)).toEqual([
      createMediaFileRef({ index: 0, messageId: 'msg_current', type: 'image' }),
      createMediaFileRef({ index: 0, messageId: 'msg_older', type: 'image' }),
    ]);
  });

  it('resolves the user message before the tool-call trigger for shorthand refs', () => {
    const conversation = [
      { id: 'msg_older', role: 'user' },
      { id: 'msg_current', role: 'user' },
      { id: 'msg_assistant', role: 'assistant' },
      { id: 'msg_tool', role: 'tool' },
    ];

    expect(resolveCurrentUserMessageId(conversation, 'msg_assistant')).toBe('msg_current');
    expect(resolveCurrentUserMessageId(conversation, 'msg_tool')).toBe('msg_current');
  });

  it('falls back to the last user message when the trigger is not active', () => {
    const conversation = [
      { id: 'msg_older', role: 'user' },
      { id: 'msg_current', role: 'user' },
      { id: 'msg_assistant', role: 'assistant' },
    ];

    expect(resolveCurrentUserMessageId(conversation, 'msg_archived')).toBe('msg_current');
    expect(resolveCurrentUserMessageId(conversation)).toBe('msg_current');
  });
});
