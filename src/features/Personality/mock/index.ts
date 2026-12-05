import type {
  PersonalityHistoryDetail,
  PersonalityHistoryDetailResponse,
  PersonalityHistoryItem,
  PersonalityHistoryResponse,
  PersonalityProfileResponse,
  PersonalityRollbackResponse,
  PersonalityService,
} from '../contract';
import { mockHistory, mockProfile } from './data';

/**
 * In-memory implementation of the `personality.*` contract.
 *
 * `?personalityMock=empty|error|loading` switches the page into the states the
 * acceptance pass has to show; everything else renders the demo document. When
 * the TRPC procedures land this module is deleted and the page consumes the real
 * client — no component above it knows where the data came from.
 */
const mockState = {
  history: structuredClone(mockHistory),
  profile: structuredClone(mockProfile),
};

const wait = (ms = 260) => new Promise((resolve) => setTimeout(resolve, ms));

const readMode = () => {
  if (typeof window === 'undefined') return null;
  return new URLSearchParams(window.location.search).get('personalityMock');
};

const guardMode = async () => {
  const mode = readMode();
  if (mode === 'loading') return new Promise<never>(() => {});
  await wait();
  if (mode === 'error') {
    throw new Error('personality request failed');
  }
};

const toHistoryItem = (detail: PersonalityHistoryDetail): PersonalityHistoryItem => ({
  createdAt: detail.createdAt,
  editedBy: detail.editedBy,
  id: detail.id,
  nextVersion: detail.nextVersion,
  previousVersion: detail.previousVersion,
  sourceIds: detail.sourceIds,
});

export const personalityMockService: PersonalityService = {
  async getHistoryDetail({ id }): Promise<PersonalityHistoryDetailResponse> {
    await guardMode();
    const item = mockState.history.find((entry) => entry.id === id);
    if (!item) throw new Error(`Unknown personality history id: ${id}`);
    return { item: structuredClone(item) };
  },

  async getProfile(): Promise<PersonalityProfileResponse> {
    await guardMode();
    if (readMode() === 'empty') return { profile: null };
    return { profile: structuredClone(mockState.profile) };
  },

  async listHistory(): Promise<PersonalityHistoryResponse> {
    await guardMode();
    if (readMode() === 'empty') return { items: [] };
    return {
      items: mockState.history.map((item) => toHistoryItem(item)),
    };
  },

  async rollback({ toVersion }): Promise<PersonalityRollbackResponse> {
    await guardMode();
    const target = mockState.history.find((item) => item.nextVersion === toVersion);
    if (!target) throw new Error(`Unknown personality version: ${toVersion}`);

    const currentVersion = mockState.profile.version;
    const nextVersion = Math.max(...mockState.history.map((item) => item.nextVersion ?? 0)) + 1;
    const now = new Date();

    mockState.profile = {
      ...mockState.profile,
      document: structuredClone(target.document),
      updatedAt: now,
      version: nextVersion,
    };

    mockState.history.unshift({
      createdAt: now,
      diff: [{ after: toVersion, before: currentVersion, path: 'rollback.fromVersion' }],
      document: structuredClone(target.document),
      editedBy: 'user',
      id: `personality_history_v${nextVersion}`,
      memoryIds: [...target.memoryIds],
      metadata: { model: 'demo-model', promptVersion: 'personality-rollback' },
      nextVersion,
      previousVersion: currentVersion,
      reasoning: `Rolled back to the snapshot stored with version ${toVersion}.`,
      sourceIds: [...target.sourceIds],
    });

    return { version: nextVersion };
  },
};

export type { PersonalityHistoryItem };
