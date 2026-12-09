import { describe, expect, it, vi } from 'vitest';

import { LayersEnum } from '@/types/userMemory';

import {
  applyIncrementalGate,
  type GateCandidate,
  type GateNeighbor,
  INCREMENTAL_GATE,
} from './incrementalGate';

const context = {
  layer: LayersEnum.Preference,
  sourceId: 'topic-1',
  userId: 'user-1',
};

const candidate = (relation?: GateCandidate['relation']): GateCandidate => ({
  id: 'new-1',
  relation,
  summary: 'Always answer in Chinese',
});

const neighbor = (similarity: number, id = 'old-1'): GateNeighbor => ({
  id,
  similarity,
  state: 'active',
});

const makeDeps = (neighbors: GateNeighbor[]) => ({
  bumpAccess: vi.fn(async () => {}),
  demote: vi.fn(async () => {}),
  findNeighbors: vi.fn(async () => neighbors),
  insert: vi.fn(async () => 'inserted-1'),
  log: vi.fn(),
});

describe('incremental write gate', () => {
  it('does not insert a duplicate and increments the access count', async () => {
    const deps = makeDeps([neighbor(INCREMENTAL_GATE.sameConclusionSimilarity + 0.01)]);

    const result = await applyIncrementalGate([candidate('reinforce')], deps, context);

    expect(result.ids).toEqual([]);
    expect(result.counts).toEqual({ add: 0, reinforce: 1, supersede: 0 });
    expect(deps.bumpAccess).toHaveBeenCalledWith('old-1');
    expect(deps.insert).not.toHaveBeenCalled();
    expect(deps.log).toHaveBeenCalledWith(expect.stringContaining('memory.gate.reinforce'));
  });

  it('demotes a superseded neighbor without overwriting it, and inserts the new item as hypothesis', async () => {
    const deps = makeDeps([neighbor(0.97)]);

    const result = await applyIncrementalGate([candidate('supersede')], deps, context);

    expect(result.ids).toEqual(['inserted-1']);
    expect(result.counts).toEqual({ add: 0, reinforce: 0, supersede: 1 });
    expect(deps.demote).toHaveBeenCalledWith('old-1', 'hypothesis');
    expect(deps.insert).toHaveBeenCalledWith(candidate('supersede'), 'hypothesis');
    expect(deps.bumpAccess).not.toHaveBeenCalled();
  });

  it('inserts normally when no neighbor is similar', async () => {
    const deps = makeDeps([neighbor(INCREMENTAL_GATE.sameConclusionSimilarity - 0.01)]);

    const result = await applyIncrementalGate([candidate('new')], deps, context);

    expect(result.ids).toEqual(['inserted-1']);
    expect(result.counts).toEqual({ add: 1, reinforce: 0, supersede: 0 });
    expect(deps.insert).toHaveBeenCalledWith(candidate('new'), 'active');
    expect(deps.bumpAccess).not.toHaveBeenCalled();
  });

  it('falls back to insertion when the gate lookup fails', async () => {
    const deps = makeDeps([]);
    deps.findNeighbors.mockRejectedValueOnce(new Error('search unavailable'));

    const result = await applyIncrementalGate([candidate('reinforce')], deps, context);

    expect(result.ids).toEqual(['inserted-1']);
    expect(result.counts.add).toBe(1);
    expect(deps.log).toHaveBeenCalledWith(expect.stringContaining('memory.gate.fallback'));
  });
});
