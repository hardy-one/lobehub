/**
 * One round's material, in the shape the extraction service and the extractor both read.
 *
 * This module is dependency-free on purpose: `retrieval` builds it from the database, `service`
 * consumes it, and neither has to import the other to name it.
 */
export type PersonalityExtractionInput = {
  capturedAt?: Date;
  language?: string;
  messageIds: string[];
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

export const buildPersonalityExtractorInput = (params: {
  capturedAt?: Date;
  language?: string;
  messageIds: string[];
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
  language: params.language,
  messageIds: params.messageIds,
  recentMessages: params.recentMessages,
  retrievedContexts: params.retrievedContexts,
  retrievedIdentitiesContext: params.retrievedIdentitiesContext,
  sessionDate: params.sessionDate,
  sourceIds: params.sourceIds,
  topK: params.topK,
  userMessageCount: params.userMessageCount,
  username: params.username,
});
