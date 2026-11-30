// @vitest-environment node
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { AgentDocument, AgentDocumentModel } from '@/database/models/agentDocuments';

import { findReadableDocumentById } from './findReadableDocument';

const UUID_ID = '11111111-1111-4111-8111-111111111111';
const BACKING_ID = 'doc-1';

const makeRow = (agentId = 'agent'): AgentDocument =>
  ({
    id: UUID_ID,
    agentId,
    accessSelf: 2,
    content: 'stored content',
    editorData: { root: { children: [] } },
    fileType: 'text/markdown',
    templateId: null,
  }) as unknown as AgentDocument;

const model = {
  findById: vi.fn(),
  findByDocumentId: vi.fn(),
} as unknown as AgentDocumentModel & {
  findById: ReturnType<typeof vi.fn>;
  findByDocumentId: ReturnType<typeof vi.fn>;
};

beforeEach(() => {
  vi.clearAllMocks();
  model.findById.mockImplementation(async () => makeRow());
  model.findByDocumentId.mockImplementation(async () => makeRow());
});

describe('findReadableDocumentById', () => {
  it('resolves a binding UUID with findById and returns the raw row untouched', async () => {
    const row = await findReadableDocumentById(model, UUID_ID, 'agent');

    expect(row).toMatchObject({ id: UUID_ID, accessSelf: 2, content: 'stored content' });
    expect(model.findById).toHaveBeenCalledWith(UUID_ID);
    expect(model.findByDocumentId).not.toHaveBeenCalled();
  });

  it('resolves a backing document id with findByDocumentId', async () => {
    await findReadableDocumentById(model, BACKING_ID, 'agent');

    expect(model.findByDocumentId).toHaveBeenCalledWith('agent', BACKING_ID);
    expect(model.findById).not.toHaveBeenCalled();
  });

  it('returns undefined for a document owned by another agent', async () => {
    model.findById.mockResolvedValueOnce(makeRow('other'));

    expect(await findReadableDocumentById(model, UUID_ID, 'agent')).toBeUndefined();
  });

  it('returns undefined for a non-UUID id without an agent id', async () => {
    expect(await findReadableDocumentById(model, BACKING_ID)).toBeUndefined();
    expect(model.findByDocumentId).not.toHaveBeenCalled();
  });
});
