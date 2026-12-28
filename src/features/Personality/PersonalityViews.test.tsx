import {
  MBTI_TYPE_DESCRIPTIONS,
  PERSONALITY_BIG_FIVE_ASPECTS,
  PERSONALITY_BIG_FIVE_FACETS,
  type PersonalityBigFiveFacet,
  type PersonalityFacetObservation,
  type UserPersonalityDocument,
} from '@lobechat/types';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import BigFiveView from './components/BigFiveView';
import EvidenceDrawer from './components/EvidenceDrawer';
import HistoryDetailDrawer from './components/HistoryDetailDrawer';
import HistoryTimeline from './components/HistoryTimeline';
import MbtiView from './components/MbtiView';
import ProfileHeader from './components/ProfileHeader';

/** The components read `i18n.language`; tests switch it to drive the copy language. */
const { i18nMock } = vi.hoisted(() => ({ i18nMock: { language: 'en-US' } }));

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    i18n: i18nMock,
    t: (key: string, params?: Record<string, unknown>) =>
      params ? `${key}:${JSON.stringify(params)}` : key,
  }),
}));

vi.mock('@lobehub/ui', () => ({
  Button: ({ children, onClick }: { children?: ReactNode; onClick?: () => void }) => (
    <button type={'button'} onClick={onClick}>
      {children}
    </button>
  ),
  confirmModal: vi.fn(),
  toast: { error: vi.fn(), success: vi.fn() },
  ActionIcon: ({
    'aria-label': ariaLabel,
    onClick,
  }: {
    'aria-label'?: string;
    'onClick'?: () => void;
  }) => (
    <button aria-label={ariaLabel} type={'button'} onClick={onClick}>
      toggle
    </button>
  ),
  Drawer: ({
    children,
    open,
    title,
  }: {
    children?: ReactNode;
    open?: boolean;
    title?: ReactNode;
  }) =>
    open ? (
      <div role={'dialog'}>
        <div>{title}</div>
        {children}
      </div>
    ) : null,
  Empty: ({ description, title }: { description?: ReactNode; title?: ReactNode }) => (
    <div>
      <div>{title}</div>
      <div>{description}</div>
    </div>
  ),
  Icon: () => null,
  Tag: ({ children }: { children?: ReactNode }) => <span>{children}</span>,
  Text: ({ children }: { children?: ReactNode }) => <span>{children}</span>,
  Skeleton: () => <div />,
}));

const createFullDocument = (): UserPersonalityDocument => ({
  bigFive: {
    aspects: PERSONALITY_BIG_FIVE_ASPECTS.map((aspect, index) => ({
      aspect,
      confidence: 0.8,
      score: 70 + index,
    })),
    domains: [
      { confidence: 0.9, domain: 'O', level: 'high', score: 82 },
      { confidence: 0.85, domain: 'C', level: 'medium', score: 84 },
      { confidence: 0.8, domain: 'E', level: 'low', score: 86 },
      { confidence: 0.75, domain: 'A', level: 'medium', score: 88 },
      { confidence: 0.88, domain: 'N', level: 'low', score: 90 },
    ],
    facets: PERSONALITY_BIG_FIVE_FACETS.map((facet, index) => ({
      confidence: 0.8,
      evidence:
        facet === 'O1'
          ? [
              {
                capturedAt: new Date('2026-12-01T10:00:00Z'),
                messageIds: ['m1'],
                quote: 'Explores unconventional architectures first',
                rationale: 'Shows strong imaginative exploration',
                sourceIds: ['s1'],
                traitRef: 'bigFive.facets.O1',
                weight: 0.9,
              },
            ]
          : [],
      facet,
      score: 10 + index,
    })),
  },
  conclusion: 'Structured yet exploratory thinker.',
  mbti: {
    dimensions: [
      {
        clarity: 'clear',
        dimension: 'EI',
        evidence: [
          {
            capturedAt: new Date('2026-12-01T10:00:00Z'),
            messageIds: ['m2'],
            quote: 'Synthesizes disparate bugs into one root pattern',
            rationale: 'Convergent long-range pattern recognition',
            sourceIds: ['s2'],
            traitRef: 'mbti.dimensions.EI',
            weight: 0.95,
          },
        ],
        lean: 'I',
      },
      { clarity: 'clear', dimension: 'SN', evidence: [], lean: 'N' },
      { clarity: 'clear', dimension: 'TF', evidence: [], lean: 'T' },
      { clarity: 'clear', dimension: 'JP', evidence: [], lean: 'J' },
    ],
    type: 'INTJ',
  },
});

afterEach(() => {
  cleanup();
  i18nMock.language = 'en-US';
});
const observation = (
  facet: PersonalityBigFiveFacet,
  overrides: Partial<PersonalityFacetObservation> = {},
): PersonalityFacetObservation => ({
  answeredIndicators: 0,
  coverage: 'none',
  facet,
  hit: 0,
  miss: 0,
  n: 0,
  nA: 0,
  pending: 0,
  tier: 'none',
  totalIndicators: 4,
  ...overrides,
});

const createObservations = (
  overrides: Partial<Record<PersonalityBigFiveFacet, Partial<PersonalityFacetObservation>>> = {},
): PersonalityFacetObservation[] =>
  PERSONALITY_BIG_FIVE_FACETS.map((facet) => observation(facet, overrides[facet]));

describe('Personality v3 views', () => {
  it('renders level words and textual coverage without a score, bar or level tag', () => {
    const onSelect = vi.fn();
    const observations = createObservations({
      C1: { answeredIndicators: 2, coverage: 'half', hit: 4, n: 4, tier: 'moderate' },
      C2: { answeredIndicators: 1, coverage: 'few', hit: 1, miss: 6, n: 7, tier: 'few' },
      C4: { answeredIndicators: 4, coverage: 'most', hit: 70, n: 70, tier: 'strong' },
    });

    const { container } = render(<BigFiveView observations={observations} onSelect={onSelect} />);

    expect(screen.getByText('personality.bigFive.mbtiNote')).toBeTruthy();
    expect(screen.getByText('personality.bigFive.level.strong')).toBeTruthy();
    expect(screen.getByText('personality.bigFive.level.moderate')).toBeTruthy();
    expect(screen.getByText('personality.bigFive.level.few')).toBeTruthy();
    expect(screen.getAllByText('personality.bigFive.level.none').length).toBeGreaterThan(0);
    expect(screen.getByText('personality.bigFive.coverage.most')).toBeTruthy();
    expect(screen.getByText('personality.bigFive.coverage.half')).toBeTruthy();
    expect(screen.getByText('personality.bigFive.coverage.few')).toBeTruthy();
    expect(screen.getAllByText('personality.bigFive.coverage.none').length).toBeGreaterThan(0);

    for (const facet of PERSONALITY_BIG_FIVE_FACETS) {
      const list = globalThis.document.getElementById(`personality-domain-${facet[0]}-facets`);
      expect(list?.textContent).toContain(facet);
    }

    expect(container.querySelector('[role="meter"]')).toBeNull();
    expect(container.textContent).not.toContain(' / 100');
    expect(container.textContent).not.toContain('82');
    expect(container.textContent).not.toContain('personality.level.');

    fireEvent.click(screen.getByText('personality.facet.bigFive.O1'));
    expect(onSelect).toHaveBeenCalledWith({ id: 'O1', kind: 'facet' });
  });

  it('shows the no-data state instead of the retired readings when a row has no ledger', () => {
    const onSelect = vi.fn();

    const { container } = render(<BigFiveView onSelect={onSelect} />);

    expect(screen.getByText('personality.bigFive.noData.title')).toBeTruthy();
    expect(screen.getByText('personality.bigFive.noData.description')).toBeTruthy();
    expect(container.textContent).not.toContain('personality.bigFive.level.');
    expect(container.textContent).not.toContain('personality.facet.bigFive.');
    expect(container.textContent).not.toContain(' / 100');
    expect(container.textContent).not.toContain('82');
    expect(container.querySelector('[role="meter"]')).toBeNull();
  });

  it('explains an uncovered facet and still reports the covered ones on a partial row', () => {
    const onSelect = vi.fn();
    const observations = createObservations({
      E1: { answeredIndicators: 1, coverage: 'few', hit: 2, n: 2, tier: 'moderate' },
      O3: { answeredIndicators: 2, coverage: 'half', hit: 1, miss: 5, n: 6, tier: 'few' },
    });

    const { container } = render(<BigFiveView observations={observations} onSelect={onSelect} />);

    expect(screen.getByText('personality.bigFive.level.moderate')).toBeTruthy();
    expect(screen.getByText('personality.bigFive.level.few')).toBeTruthy();
    expect(screen.getAllByText('personality.bigFive.level.noneHint').length).toBeGreaterThan(0);
    expect(container.textContent).not.toContain('personality.bigFive.noData.title');

    // A domain with fewer than four covered facets must say it cannot conclude yet.
    expect(container.textContent).toContain('personality.bigFive.domain.insufficient');
  });

  it('puts the judgement counts in the evidence drawer, not in the main view', () => {
    const document = createFullDocument();
    const observations = createObservations({
      C4: {
        answeredIndicators: 4,
        coverage: 'most',
        hit: 25,
        miss: 2,
        n: 27,
        tier: 'strong',
      },
    });

    const { container } = render(
      <EvidenceDrawer
        document={document}
        observations={observations}
        selection={{ id: 'C4', kind: 'facet' }}
        onClose={vi.fn()}
      />,
    );

    expect(container.textContent).toContain('personality.evidence.decisions:{"count":27}');
    expect(container.textContent).toContain(
      'personality.evidence.coverage:{"answered":4,"total":4}',
    );
    expect(container.textContent).toContain('personality.evidence.hitMiss:{"hit":25,"miss":2}');
    expect(container.textContent).not.toContain(' / 100');
    expect(container.querySelector('[role="meter"]')).toBeNull();
  });

  it('renders the MBTI type and four dimension tiles without a function stack', () => {
    const document = createFullDocument();
    const onSelect = vi.fn();

    const { container } = render(<MbtiView document={document} onSelect={onSelect} />);

    expect(screen.getByText('INTJ')).toBeTruthy();
    expect(screen.getByText(MBTI_TYPE_DESCRIPTIONS.INTJ.en)).toBeTruthy();

    expect(container.textContent).toContain('personality.dimension.EI');
    expect(container.textContent).not.toMatch(/step\s*II/i);
  });

  it('shows the accumulated strength and clear rounds on a dimension tile', () => {
    const document = createFullDocument();
    document.mbti.dimensions[0] = {
      ...document.mbti.dimensions[0],
      clarity: 'clear',
      clearRounds: 2,
      strength: 'stable',
    };

    const { container } = render(<MbtiView document={document} onSelect={vi.fn()} />);

    expect(container.textContent).toContain('personality.strength.stable');
    expect(container.textContent).toContain('personality.strength.rounds');
  });

  it('renders a pending notice only when a dimension is waiting for confirmation', () => {
    const document = createFullDocument();
    const metadataState = {
      pending: { TF: { lean: 'F', rounds: 1 } },
      typeSwitch: null,
    };

    const pending = render(
      <MbtiView document={document} metadataState={metadataState} onSelect={vi.fn()} />,
    );
    expect(screen.getByText('personality.pending.notice', { exact: false })).toBeTruthy();
    expect(pending.container.textContent).toContain(
      'personality.pending.notice:{"dimensions":"personality.dimension.poles.TF"}',
    );

    cleanup();

    const settled = render(
      <MbtiView
        document={document}
        metadataState={{ pending: {}, typeSwitch: null }}
        onSelect={vi.fn()}
      />,
    );
    expect(settled.container.textContent).not.toContain('personality.pending.notice');
  });

  it('renders every dimension clarity state without a numeric score', () => {
    const document = createFullDocument();
    document.mbti.dimensions = [
      { clarity: 'clear', dimension: 'EI', evidence: [], lean: 'I' },
      { clarity: 'weak', dimension: 'SN', evidence: [], lean: 'N' },
      { clarity: 'undetermined', dimension: 'TF', evidence: [], lean: 'undetermined' },
      { clarity: 'clear', dimension: 'JP', evidence: [], lean: 'J' },
    ];

    const { container } = render(<MbtiView document={document} onSelect={vi.fn()} />);

    expect(container.textContent).toContain('personality.clarity.clear');
    expect(container.textContent).toContain('personality.clarity.weak');
    expect(container.textContent).toContain('personality.clarity.undetermined');
    expect(container.textContent).not.toMatch(/confidence|percent|%/i);
  });

  it('renders a legacy document without dimensions from its type', () => {
    const fullDocument = createFullDocument();
    const { dimensions: _dimensions, ...mbti } = fullDocument.mbti;
    const document = {
      ...fullDocument,
      mbti: mbti as UserPersonalityDocument['mbti'],
    };

    const { container } = render(<MbtiView document={document} onSelect={vi.fn()} />);

    expect(screen.getByText('INTJ')).toBeTruthy();
    expect(container.textContent).toContain('personality.pole.I');
    expect(container.textContent).toContain('personality.pole.N');
    expect(container.textContent).toContain('personality.pole.T');
    expect(container.textContent).toContain('personality.pole.J');
    expect(container.textContent).toContain('personality.clarity.weak');
  });

  it('renders the Chinese MBTI copy when the interface language is zh-CN', () => {
    i18nMock.language = 'zh-CN';
    const document = createFullDocument();
    const onSelect = vi.fn();

    const mbti = render(<MbtiView document={document} onSelect={onSelect} />);

    expect(screen.getByText(MBTI_TYPE_DESCRIPTIONS.INTJ['zh-CN'])).toBeTruthy();

    expect(mbti.container.textContent).not.toContain(MBTI_TYPE_DESCRIPTIONS.INTJ.en);
  });

  it('falls back to the English copy for an interface language without a translation', () => {
    i18nMock.language = 'ja-JP';
    const document = createFullDocument();

    const { container } = render(<MbtiView document={document} onSelect={vi.fn()} />);

    expect(screen.getByText(MBTI_TYPE_DESCRIPTIONS.INTJ.en)).toBeTruthy();
    expect(container.textContent).not.toContain(MBTI_TYPE_DESCRIPTIONS.INTJ['zh-CN']);
  });

  it('reads drawer evidence directly from trait entries without document.evidence', () => {
    const document = createFullDocument();

    const { rerender } = render(
      <EvidenceDrawer
        document={document}
        selection={{ id: 'O1', kind: 'facet' }}
        onClose={vi.fn()}
      />,
    );

    expect(screen.getByText('Explores unconventional architectures first')).toBeTruthy();
    expect(screen.getByText('Shows strong imaginative exploration')).toBeTruthy();

    rerender(
      <EvidenceDrawer
        document={document}
        selection={{ id: 'EI', kind: 'dimension' }}
        onClose={vi.fn()}
      />,
    );

    expect(screen.getByText('Synthesizes disparate bugs into one root pattern')).toBeTruthy();
  });

  it('replaces a legacy revision body with the old-scoring note and no readings', () => {
    const document = createFullDocument();

    const { container } = render(
      <HistoryDetailDrawer
        currentVersion={2}
        isRollingBack={false}
        open={true}
        status={'ready'}
        detail={{
          createdAt: new Date('2026-12-01T10:00:00Z'),
          diff: null,
          document,
          editedBy: 'agent',
          id: 'h1',
          memoryIds: [],
          metadata: { model: 'legacy-model' },
          metadataState: { pending: {}, typeSwitch: null },
          nextVersion: 1,
          previousVersion: 0,
          reasoning: null,
          sourceIds: [],
        }}
        onClose={vi.fn()}
        onRetry={vi.fn()}
        onRollback={vi.fn()}
      />,
    );

    expect(container.textContent).toContain('personality.history.legacyReading');
    expect(container.textContent).not.toContain('personality.history.ledgerReading');
    expect(container.textContent).not.toContain('personality.domain.');
    expect(container.textContent).not.toContain('82');
  });

  it('keeps the MBTI block and the ledger note for a ledger revision', () => {
    const document = createFullDocument();

    const { container } = render(
      <HistoryDetailDrawer
        currentVersion={2}
        isRollingBack={false}
        open={true}
        status={'ready'}
        detail={{
          createdAt: new Date('2026-12-01T10:00:00Z'),
          diff: null,
          document,
          editedBy: 'agent',
          id: 'h2',
          memoryIds: [],
          metadata: { evidenceLedger: { rollup: {}, version: 1, windows: [] } },
          metadataState: { pending: {}, typeSwitch: null },
          nextVersion: 1,
          previousVersion: 0,
          reasoning: null,
          sourceIds: [],
        }}
        onClose={vi.fn()}
        onRetry={vi.fn()}
        onRollback={vi.fn()}
      />,
    );

    expect(container.textContent).toContain('INTJ');
    expect(container.textContent).toContain('personality.history.ledgerReading');
    expect(container.textContent).not.toContain('personality.history.legacyReading');
    expect(container.textContent).not.toContain('82');
  });

  it('heads the conclusion without repeating the version tag in the profile header', () => {
    const document = createFullDocument();

    const { container } = render(
      <ProfileHeader
        profile={{
          document,
          metadata: null,
          metadataState: { pending: {}, typeSwitch: null },
          state: 'persistent',
          updatedAt: new Date('2026-12-01T10:00:00Z'),
          userId: 'u1',
          version: 1,
        }}
        onDelete={async () => {}}
      />,
    );

    expect(container.textContent).not.toContain('personality.version');
    expect(container.textContent).not.toContain('Version 1');
    expect(screen.getByText('personality.conclusion')).toBeTruthy();
    expect(screen.getByText('Structured yet exploratory thinker.')).toBeTruthy();
    expect(screen.getByText('personality.state.persistent')).toBeTruthy();
  });
  it('renders a normal MBTI type in each history timeline row', () => {
    render(
      <HistoryTimeline
        activeId={null}
        currentVersion={2}
        status={'ready'}
        items={[
          {
            createdAt: new Date('2026-12-01T10:00:00Z'),
            document: { mbti: { type: 'INTJ' } },
            editedBy: 'user',
            id: 'h1',
            nextVersion: 2,
            previousVersion: 1,
            sourceIds: [],
          },
        ]}
        onRetry={vi.fn()}
        onSelect={vi.fn()}
      />,
    );
    expect(screen.getByText('personality.history.type:{"type":"INTJ"}')).toBeTruthy();
  });

  it('renders an MBTI type containing X verbatim in the history timeline', () => {
    render(
      <HistoryTimeline
        activeId={null}
        currentVersion={2}
        status={'ready'}
        items={[
          {
            createdAt: new Date('2026-12-01T10:00:00Z'),
            document: { mbti: { type: 'ISXJ' } },
            editedBy: 'agent',
            id: 'h1',
            nextVersion: 2,
            previousVersion: 1,
            sourceIds: [],
          },
        ]}
        onRetry={vi.fn()}
        onSelect={vi.fn()}
      />,
    );

    expect(screen.getByText('personality.history.type:{"type":"ISXJ"}')).toBeTruthy();
  });

  it('renders a legacy history row with a type but no dimensions', () => {
    render(
      <HistoryTimeline
        activeId={null}
        currentVersion={1}
        status={'ready'}
        items={[
          {
            createdAt: new Date('2026-12-01T10:00:00Z'),
            document: { mbti: { type: 'ENTP' } },
            editedBy: 'agent',
            id: 'legacy',
            nextVersion: 1,
            previousVersion: 0,
            sourceIds: [],
          },
        ]}
        onRetry={vi.fn()}
        onSelect={vi.fn()}
      />,
    );

    expect(screen.getByText('personality.history.type:{"type":"ENTP"}')).toBeTruthy();
  });

  it('omits the type block entirely when a history row has no type', () => {
    const { container } = render(
      <HistoryTimeline
        activeId={null}
        currentVersion={1}
        status={'ready'}
        items={[
          {
            createdAt: new Date('2026-12-01T10:00:00Z'),
            editedBy: 'agent',
            id: 'missing',
            nextVersion: 1,
            previousVersion: 0,
            sourceIds: [],
          },
        ]}
        onRetry={vi.fn()}
        onSelect={vi.fn()}
      />,
    );

    expect(container.textContent).not.toContain('personality.history.type');
    expect(screen.getByText('personality.timeline.item:{"version":1}')).toBeTruthy();
  });
});
