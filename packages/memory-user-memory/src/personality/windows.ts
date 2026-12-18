/**
 * Window cutting for the Big Five evidence ledger.
 *
 * A window is a message interval that is submitted on its own and produces its own batch of
 * judgements. It is an aggregation unit of the ledger, never a read unit: messages are still read
 * from the stored message cursor, and a round turns whatever it read into one or more windows.
 *
 * The nominal size is `K = 20` messages because a round must hold at least three fresh User
 * utterances to run at all, while one round reads at most a bounded batch of messages: 20 is large
 * enough for several behaviour families to appear and small enough not to melt a whole topic into
 * one lump. Two adjustments keep a window from cutting a topic in half:
 *
 * - a window that reaches `K` messages continues while the next message belongs to the same
 *   source (topic), for at most `EXTENSION_LIMIT` more messages, and is marked `extended`;
 * - the tail of a round is kept as a window marked `partial` rather than dropped, because the
 *   message cursor has already consumed those messages — dropping them would lose their evidence
 *   for good.
 */

/** A message a round may judge. Only `user` rows can be quoted as evidence. */
export interface PersonalityMaterialMessage {
  content: string;
  createdAt: Date;
  id: string;
  role: 'assistant' | 'user';
  /** Topic id, used as the evidence `sourceId`. */
  sourceId?: string;
}

/** Nominal window size, in messages. */
export const PERSONALITY_WINDOW_SIZE = 20;

/** How many extra messages a window may take to finish the topic it ends in. */
export const PERSONALITY_WINDOW_EXTENSION_LIMIT = 5;

/** One message interval, ready to be judged. */
export interface PersonalityWindow {
  extended: boolean;
  messages: PersonalityMaterialMessage[];
  partial: boolean;
  /** `w-<YYYYMMDDHHmm>-<last message id, 8 chars>`; recomputable from the messages alone. */
  windowId: string;
}

const pad = (value: number): string => String(value).padStart(2, '0');

/** `w-<YYYYMMDDHHmm>-<last id, 8>` in UTC, so the id does not depend on the machine's timezone. */
export const buildWindowId = (messages: readonly PersonalityMaterialMessage[]): string => {
  const last = messages.at(-1);
  if (!last) throw new RangeError('A personality window needs at least one message.');

  const at = last.createdAt;
  const stamp = `${at.getUTCFullYear()}${pad(at.getUTCMonth() + 1)}${pad(at.getUTCDate())}${pad(
    at.getUTCHours(),
  )}${pad(at.getUTCMinutes())}`;

  return `w-${stamp}-${last.id.slice(0, 8)}`;
};

const escapeXmlText = (text: string) =>
  text.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;');

const escapeXmlAttribute = (text: string) => escapeXmlText(text).replaceAll('"', '&quot;');

/**
 * Renders one window as the `<recent_messages>` block its prompt describes. Message ids, roles and
 * source ids are rendered as attributes because they are the only legal citation targets: a
 * judgement that quotes a message has to name an id that appears here.
 */
export const formatPersonalityWindowMaterial = (
  messages: readonly PersonalityMaterialMessage[],
): string => {
  const items = messages.map(
    (message) =>
      `<message id="${escapeXmlAttribute(message.id)}" role="${escapeXmlAttribute(message.role)}" created_at="${message.createdAt.toISOString()}"${message.sourceId ? ` source_id="${escapeXmlAttribute(message.sourceId)}"` : ''}>${escapeXmlText(message.content)}</message>`,
  );

  return `<recent_messages count="${messages.length}">\n${items.join('\n')}\n</recent_messages>`;
};

/**
 * Cuts a round's messages into windows. The returned windows always cover every message, in order,
 * so no material is silently dropped between two windows.
 */
export const buildPersonalityWindows = (
  messages: readonly PersonalityMaterialMessage[],
  size: number = PERSONALITY_WINDOW_SIZE,
): PersonalityWindow[] => {
  if (!Number.isInteger(size) || size < 1) {
    throw new RangeError(`A personality window size must be a positive integer, received ${size}.`);
  }

  const windows: PersonalityWindow[] = [];
  let start = 0;

  while (start < messages.length) {
    let end = Math.min(start + size, messages.length);
    let extended = false;

    // Finish the topic the window ends in, within the extension bound.
    const lastSource = messages[end - 1]?.sourceId;
    if (end < messages.length && lastSource) {
      const limit = Math.min(end + PERSONALITY_WINDOW_EXTENSION_LIMIT, messages.length);
      let cursor = end;
      while (cursor < limit && messages[cursor]?.sourceId === lastSource) {
        cursor += 1;
        extended = true;
      }
      end = cursor;
    }

    const slice = messages.slice(start, end);
    windows.push({
      extended,
      messages: slice,
      partial: slice.length < size,
      windowId: buildWindowId(slice),
    });
    start = end;
  }

  return windows;
};
