import type { PersonalityMaterialMessage } from '@lobechat/memory-user-memory';
import type { PersonalityBackfillCursor } from '@lobechat/types';

/**
 * One round's material, in the shape the extraction service and the extractor both read.
 *
 * This module keeps its runtime dependencies empty on purpose: `retrieval` builds it from the
 * database, `service` consumes it, and neither has to import the other to name it. The one import
 * is the message shape the ledger verifies quotations against, and it is type-only.
 */
export type PersonalityExtractionInput = {
  capturedAt?: Date;
  /**
   * ISO timestamp at which this round finished reading messages. It is stamped after the reads,
   * never before them, so a message the reads already returned is at or before it.
   *
   * Stored as the cursor's `lastRunAt`: a message that arrives afterwards is unprocessed next time
   * even when its `createdAt` falls before the cursor, so the round cannot swallow it.
   */
  collectedAt?: string;
  language?: string;
  messageIds: string[];
  /**
   * Structured messages of this round, in order. The extractor cuts them into judgement windows and
   * checks every `hit` quotation against the message it cites; the rendered `recentMessages` block
   * alone cannot prove where a quotation came from.
   */
  messages?: PersonalityMaterialMessage[];
  /** Rendered `<recent_messages>` block. Without it the extractor has no User utterance to quote. */
  recentMessages?: string;
  retrievedContexts?: string[];
  retrievedIdentitiesContext?: string;
  sessionDate?: string;
  sourceIds: string[];
  topK?: number;
  /**
   * User-role messages in this round's material, counted by the collector that read the rows.
   * The threshold in `MIN_USER_MESSAGES_FOR_EXTRACTION` is applied to it.
   */
  userMessageCount: number;
  username?: string;
};

/**
 * One reverse-history backfill batch: the older messages collected for this round plus the cursor
 * the ledger's next backfill round continues from. `cursor.exhausted` is true once this batch
 * reached the beginning of the conversation.
 */
export interface PersonalityBackfillRound {
  cursor: PersonalityBackfillCursor;
  input: PersonalityExtractionInput;
}

export const buildPersonalityExtractorInput = (params: {
  capturedAt?: Date;
  collectedAt?: string;
  language?: string;
  messageIds: string[];
  /**
   * Structured messages of this round, in order. The extractor cuts them into judgement windows and
   * checks every `hit` quotation against the message it cites; the rendered `recentMessages` block
   * alone cannot prove where a quotation came from.
   */
  messages?: PersonalityMaterialMessage[];
  recentMessages?: string;
  retrievedContexts?: string[];
  retrievedIdentitiesContext?: string;
  sessionDate?: string;
  /** Source ids (topic ids) the round's messages came from; evidence must cite them exactly. */
  sourceIds: string[];
  topK?: number;
  /** User-role messages among `messageIds`, counted from the rows the collector read. */
  userMessageCount: number;
  username?: string;
}): PersonalityExtractionInput => ({
  capturedAt: params.capturedAt,
  collectedAt: params.collectedAt,
  language: params.language,
  messageIds: params.messageIds,
  messages: params.messages,
  recentMessages: params.recentMessages,
  retrievedContexts: params.retrievedContexts,
  retrievedIdentitiesContext: params.retrievedIdentitiesContext,
  sessionDate: params.sessionDate,
  sourceIds: params.sourceIds,
  topK: params.topK,
  userMessageCount: params.userMessageCount,
  username: params.username,
});

/**
 * Unprocessed User messages a round must contain before it is worth a model call.
 *
 * The threshold counts *new* material now that material is read from a cursor, so it is much lower
 * than the five the old whole-window read required: three fresh User utterances are enough for one
 * trait to show up more than once, and a round that never accumulates a third would otherwise keep
 * the profile frozen. Below it the round is skipped before any model call or write and the cursor
 * stays put, so the next round adds its messages to these instead of losing them.
 *
 * Both readers share it: `service` applies it to a round's material, and `retrieval` keeps scanning
 * forward until it can be met, so a sparse conversation is never pinned to one batch.
 */
export const MIN_USER_MESSAGES_FOR_EXTRACTION = 3;
