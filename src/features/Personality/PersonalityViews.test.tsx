import {
  BIG_FIVE_DOMAIN_DESCRIPTIONS,
  COGNITIVE_FUNCTION_DESCRIPTIONS,
  MBTI_TYPE_DESCRIPTIONS,
  PERSONALITY_BIG_FIVE_ASPECTS,
  PERSONALITY_BIG_FIVE_DOMAINS,
  PERSONALITY_BIG_FIVE_FACETS,
  PERSONALITY_COGNITIVE_FUNCTIONS,
  type UserPersonalityDocument,
} from '@lobechat/types';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import type { ReactNode } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import BigFiveView from './components/BigFiveView';
import EvidenceDrawer from './components/EvidenceDrawer';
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
    cognitiveFunctions: PERSONALITY_COGNITIVE_FUNCTIONS.map((fn, index) => ({
      confidence: 0.85,
      evidence:
        fn === 'Ni'
          ? [
              {
                capturedAt: new Date('2026-12-01T10:00:00Z'),
                messageIds: ['m2'],
                quote: 'Synthesizes disparate bugs into one root pattern',
                rationale: 'Convergent long-range pattern recognition',
                sourceIds: ['s2'],
                traitRef: 'mbti.cognitiveFunctions.Ni',
                weight: 0.95,
              },
            ]
          : [],
      function: fn,
      position: index + 1,
      strength: Number((4.6 - index * 0.3).toFixed(1)),
    })),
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

  it('renders MBTI type and cognitive function descriptions without any Step II section', () => {
    const document = createFullDocument();
    const onSelect = vi.fn();

    const { container } = render(<MbtiView document={document} onSelect={onSelect} />);

    expect(screen.getByText('INTJ')).toBeTruthy();
    expect(screen.getByText(MBTI_TYPE_DESCRIPTIONS.INTJ.en)).toBeTruthy();

    for (const fn of PERSONALITY_COGNITIVE_FUNCTIONS) {
      expect(screen.getByText(COGNITIVE_FUNCTION_DESCRIPTIONS[fn].en)).toBeTruthy();
    }

    expect(container.textContent).not.toMatch(/step\s*II/i);
  });

  it('renders the Chinese copy when the interface language is zh-CN', () => {
    i18nMock.language = 'zh-CN';
    const document = createFullDocument();
    const onSelect = vi.fn();

    const mbti = render(<MbtiView document={document} onSelect={onSelect} />);

    expect(screen.getByText(MBTI_TYPE_DESCRIPTIONS.INTJ['zh-CN'])).toBeTruthy();

    for (const fn of PERSONALITY_COGNITIVE_FUNCTIONS) {
      expect(screen.getByText(COGNITIVE_FUNCTION_DESCRIPTIONS[fn]['zh-CN'])).toBeTruthy();
    }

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
    for (const fn of PERSONALITY_COGNITIVE_FUNCTIONS) {
      expect(screen.getByText(COGNITIVE_FUNCTION_DESCRIPTIONS[fn].en)).toBeTruthy();
    }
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
        selection={{ id: 'Ni', kind: 'function' }}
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
          state: 'persistent',
          updatedAt: new Date('2026-12-01T10:00:00Z'),
          userId: 'u1',
          version: 1,
        }}
      />,
    );

    expect(container.textContent).not.toContain('personality.version');
    expect(container.textContent).not.toContain('Version 1');
    expect(screen.getByText('personality.conclusion')).toBeTruthy();
    expect(screen.getByText('Structured yet exploratory thinker.')).toBeTruthy();
    expect(screen.getByText('personality.state.persistent')).toBeTruthy();
  });
});
