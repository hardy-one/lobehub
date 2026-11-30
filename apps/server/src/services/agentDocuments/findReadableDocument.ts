import type { AgentDocument, AgentDocumentModel } from '@/database/models/agentDocuments';
import { isUuid } from '@/database/utils/uuid';

/**
 * Resolve a readable `agent_documents` row by either its own binding id (a
 * UUID, via `findById`) or its backing `documents.id` (via `findByDocumentId`,
 * which needs the agent id). Branches before querying the UUID column so a
 * backing id cannot trigger a PostgreSQL 22P02 error.
 *
 * Returns the raw row — including `editorData` — without projecting it to
 * Markdown. Callers that only need permission fields (e.g. context replay
 * access checks) use this to avoid the synchronous headless-editor export.
 */
export const findReadableDocumentById = async (
  model: AgentDocumentModel,
  id: string,
  expectedAgentId?: string,
): Promise<AgentDocument | undefined> => {
  const doc = isUuid(id)
    ? await model.findById(id)
    : expectedAgentId
      ? await model.findByDocumentId(expectedAgentId, id)
      : undefined;
  if (!doc) return undefined;
  if (expectedAgentId && doc.agentId !== expectedAgentId) return undefined;

  return doc;
};
