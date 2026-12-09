import type { LayersEnum } from '@/types/userMemory';

/**
 * Incremental write gate for identity / preference extraction.
 *
 * Thresholds are intentionally coarse constants: they are a heuristic for deciding when two
 * long-term conclusions are "the same", not a calibrated semantic-equivalence result.
 */
export const INCREMENTAL_GATE = {
  digestLimit: 20,
  /** Cosine similarity at or above this value counts as the same conclusion. */
  sameConclusionSimilarity: 0.92,
  /** How many nearest neighbors to inspect per candidate. */
  neighborLimit: 3,
} as const;

export type MemoryRelation = 'new' | 'reinforce' | 'supersede';

export interface GateCandidate {
  details?: string | null;
  embedding?: number[];
  id: string;
  relation?: MemoryRelation | string | null;
  summary: string;
}

export interface GateNeighbor {
  id: string;
  similarity: number;
  state?: string | null;
}

export interface GateEntry {
  id: string;
  state?: string | null;
}

export interface IncrementalGateDeps {
  bumpAccess: (id: string) => Promise<void>;
  demote: (id: string, state: 'hypothesis' | 'superseded') => Promise<void>;
  findNeighbors: (candidate: GateCandidate) => Promise<GateNeighbor[]>;
  insert: (candidate: GateCandidate, state: 'active' | 'hypothesis') => Promise<string>;
  log?: (event: string, payload: Record<string, unknown>) => void;
}

export interface GateCounts {
  add: number;
  reinforce: number;
  supersede: number;
}

const normalizeRelation = (value: unknown): MemoryRelation => {
  if (value === 'reinforce' || value === 'supersede') return value;
  return 'new';
};

const emitLog = (
  deps: IncrementalGateDeps,
  event: string,
  payload: Record<string, unknown>,
  layer: LayersEnum,
  sourceId: string,
  userId: string,
) => {
  (deps.log ?? console.info)(
    JSON.stringify({
      event: `memory.gate.${event}`,
      layer,
      sourceId,
      userId,
      ...payload,
    }),
  );
};

/**
 * Applies the three-way gate to a batch of candidates. Gate failures are isolated per candidate:
 * a bad neighbor lookup falls back to a normal insert and never fails the extraction round.
 */
export const applyIncrementalGate = async (
  candidates: GateCandidate[],
  deps: IncrementalGateDeps,
  context: { layer: LayersEnum; sourceId: string; userId: string },
): Promise<{ counts: GateCounts; ids: string[] }> => {
  const counts: GateCounts = { add: 0, reinforce: 0, supersede: 0 };
  const ids: string[] = [];

  for (const [index, candidate] of candidates.entries()) {
    const relation = normalizeRelation(candidate.relation);
    try {
      const neighbors = await deps.findNeighbors(candidate);
      const nearest = neighbors[0];
      const isSimilar =
        nearest && Number.isFinite(nearest.similarity)
          ? nearest.similarity >= INCREMENTAL_GATE.sameConclusionSimilarity
          : false;

      if (isSimilar && relation === 'supersede') {
        // Old conclusion is kept: it is demoted, never overwritten in place.
        const oldState = nearest.state === 'superseded' ? 'superseded' : 'hypothesis';
        await deps.demote(nearest.id, oldState);
        ids.push(await deps.insert(candidate, 'hypothesis'));
        counts.supersede += 1;
        emitLog(
          deps,
          'supersede',
          { candidateIndex: index, neighborId: nearest.id },
          context.layer,
          context.sourceId,
          context.userId,
        );
        continue;
      }

      if (isSimilar && (relation === 'reinforce' || relation === 'new')) {
        await deps.bumpAccess(nearest.id);
        counts.reinforce += 1;
        emitLog(
          deps,
          'reinforce',
          { candidateIndex: index, neighborId: nearest.id },
          context.layer,
          context.sourceId,
          context.userId,
        );
        continue;
      }

      ids.push(await deps.insert(candidate, 'active'));
      counts.add += 1;
      emitLog(
        deps,
        'add',
        { candidateIndex: index, relation },
        context.layer,
        context.sourceId,
        context.userId,
      );
    } catch (error) {
      // Gate failure must not lose the extracted memory: fall back to normal insertion.
      try {
        ids.push(await deps.insert(candidate, 'active'));
        counts.add += 1;
        emitLog(
          deps,
          'fallback',
          { candidateIndex: index, error: error instanceof Error ? error.message : String(error) },
          context.layer,
          context.sourceId,
          context.userId,
        );
      } catch (insertError) {
        emitLog(
          deps,
          'insert_failed',
          {
            candidateIndex: index,
            error: insertError instanceof Error ? insertError.message : String(insertError),
          },
          context.layer,
          context.sourceId,
          context.userId,
        );
      }
    }
  }

  return { counts, ids };
};
