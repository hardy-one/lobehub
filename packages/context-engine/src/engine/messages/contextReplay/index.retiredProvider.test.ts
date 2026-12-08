import type { ContextReplaySnapshot } from '@lobechat/types';
import { expect, it } from 'vitest';

import type { Message, PipelineContext } from '../../../types';
import { ContextReplayCoordinator } from './index';

const PERSONALITY = '<user_personality version="3">\nISTJ, methodical\n</user_personality>';
const MEMORIES_ONLY =
  '<user_memory>\n<contexts>\n<context>compiler</context>\n</contexts>\n</user_memory>';
const MEMORIES_WITH_PROFILE =
  '<user_memory>\n<contexts>\n<context>compiler</context>\n</contexts>\n' +
  `${PERSONALITY}\n</user_memory>`;

const messageText = (content: Message['content']): string =>
  typeof content === 'string'
    ? content
    : content
        .filter((part) => part.type === 'text')
        .map((part) => part.text)
        .join('\n');

/**
 * A snapshot written before the profile moved inside `<user_memory>`: the memories arrived as a
 * `UserMemoryInjector` change and the profile as a `PersonalityInjector` change of its own.
 */
const legacySnapshot = {
  changes: [
    {
      key: 'UserMemoryInjector',
      messages: [{ content: MEMORIES_ONLY, id: 'legacy:0', role: 'user' }],
      sourceIds: [],
    },
    {
      key: 'PersonalityInjector',
      messages: [{ content: PERSONALITY, id: 'legacy:1', role: 'user' }],
      sourceIds: [],
    },
  ],
  invocationId: 'm1',
  sessionKey: 'model:agent',
  sourceIds: [],
  version: 1,
} as ContextReplaySnapshot;

/** Replay the legacy snapshot as the next turn receives it, with today's single memory change. */
const replayLegacySnapshot = async () => {
  const history: Message = {
    content: 'earlier question',
    id: 'm1',
    metadata: { contextReplay: legacySnapshot },
    role: 'user',
  };
  const context = {
    messages: [history, { content: 'next question', id: 'm2', role: 'user' } as Message],
    metadata: {},
  } as PipelineContext;

  const coordinator = new ContextReplayCoordinator({ invocationId: 'a2' }, 'model:agent');
  const result = await coordinator
    .wrap({
      name: 'UserMemoryInjector',
      process: async (input) => ({
        ...structuredClone(input),
        messages: input.messages.map((message) =>
          message.id === 'm1'
            ? { ...message, content: `${MEMORIES_WITH_PROFILE}\n${messageText(message.content)}` }
            : { ...message },
        ),
      }),
    })
    .process(context);
  const materialized = await coordinator.materialize.process(result);

  return {
    // Only what the request carries: the history message keeps its snapshot in metadata, so
    // serialising whole messages would also match the stored copy this test asserts is untouched.
    content: materialized.messages.map((message) => messageText(message.content)).join('\n\n'),
    stored: legacySnapshot,
  };
};

it('skips a retired provider change so the block is replayed once', async () => {
  const { content } = await replayLegacySnapshot();

  // Two would mean the stored profile change was replayed next to the memory block that now
  // carries it; zero would mean the memory block itself was dropped.
  expect(content.match(/<user_personality /g)).toHaveLength(1);
  expect(content).not.toContain('PersonalityInjector');
});

it('leaves the stored snapshot byte-identical after skipping its change', async () => {
  const before = JSON.stringify(legacySnapshot);
  const { stored } = await replayLegacySnapshot();
  const after = JSON.stringify(stored);

  expect(Buffer.byteLength(after)).toBe(Buffer.byteLength(before));
  expect(after).toBe(before);
  // The retired change is still on disk: skipping is a read-side filter, not a rewrite.
  expect(stored.changes.map((change) => change.key)).toEqual([
    'UserMemoryInjector',
    'PersonalityInjector',
  ]);
});
