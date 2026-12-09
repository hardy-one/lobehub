import {
  BIG_FIVE_DOMAIN_DESCRIPTIONS,
  MBTI_TYPE_DESCRIPTIONS,
  PERSONALITY_BIG_FIVE_ASPECTS,
  PERSONALITY_BIG_FIVE_DOMAINS,
  PERSONALITY_BIG_FIVE_FACETS,
  type UserPersonalityDocument,
} from '@lobechat/types';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import BigFiveView from './components/BigFiveView';
import EvidenceDrawer from './components/EvidenceDrawer';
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
  Empty: ({ title }: { title?: ReactNode }) => <div>{title}</div>,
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

describe('Personality v3 views', () => {
  it('renders Big Five domains with level, shared English descriptions, and all 30 facets grouped by domain', () => {
    const document = createFullDocument();
    const onSelect = vi.fn();

    render(<BigFiveView document={document} onSelect={onSelect} />);

    for (const domainScore of document.bigFive.domains) {
      expect(screen.getByText(String(domainScore.score))).toBeTruthy();
      expect(
        screen.getByText(BIG_FIVE_DOMAIN_DESCRIPTIONS[domainScore.domain][domainScore.level].en),
      ).toBeTruthy();
    }

    for (const [index, facet] of PERSONALITY_BIG_FIVE_FACETS.entries()) {
      expect(screen.getByText(facet)).toBeTruthy();
      expect(screen.getByText(String(10 + index))).toBeTruthy();
    }

    for (const domain of PERSONALITY_BIG_FIVE_DOMAINS) {
      const list = globalThis.document.getElementById(`personality-domain-${domain}-facets`);
      expect(list).toBeTruthy();
      for (let i = 1; i <= 6; i++) {
        expect(list?.textContent).toContain(`${domain}${i}`);
      }
    }

    expect(PERSONALITY_BIG_FIVE_DOMAINS).toHaveLength(5);
    expect(PERSONALITY_BIG_FIVE_FACETS).toHaveLength(30);

    fireEvent.click(screen.getByText('O1'));
    expect(onSelect).toHaveBeenCalledWith({ id: 'O1', kind: 'facet' });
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
    const document = createFullDocument() as UserPersonalityDocument & {
      mbti: { dimensions?: unknown };
    };
    delete document.mbti.dimensions;

    const { container } = render(
      <MbtiView document={document as UserPersonalityDocument} onSelect={vi.fn()} />,
    );

    expect(screen.getByText('INTJ')).toBeTruthy();
    expect(container.textContent).toContain('personality.pole.I');
    expect(container.textContent).toContain('personality.pole.N');
    expect(container.textContent).toContain('personality.pole.T');
    expect(container.textContent).toContain('personality.pole.J');
    expect(container.textContent).toContain('personality.clarity.weak');
  });

  it('renders the Chinese copy when the interface language is zh-CN', () => {
    i18nMock.language = 'zh-CN';
    const document = createFullDocument();
    const onSelect = vi.fn();

    const mbti = render(<MbtiView document={document} onSelect={onSelect} />);

    expect(screen.getByText(MBTI_TYPE_DESCRIPTIONS.INTJ['zh-CN'])).toBeTruthy();

    expect(mbti.container.textContent).not.toContain(MBTI_TYPE_DESCRIPTIONS.INTJ.en);

    cleanup();

    const bigFive = render(<BigFiveView document={document} onSelect={onSelect} />);

    for (const domainScore of document.bigFive.domains) {
      expect(bigFive.container.textContent, domainScore.domain).toContain(
        BIG_FIVE_DOMAIN_DESCRIPTIONS[domainScore.domain][domainScore.level]['zh-CN'],
      );
    }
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
