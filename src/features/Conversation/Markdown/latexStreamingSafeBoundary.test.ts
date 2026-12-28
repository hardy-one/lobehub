import { describe, expect, it } from 'vitest';

// @ts-expect-error -- the helper is exported by our local @lobehub/ui patch; the .mjs ships without a declaration.
import { findSafeBoundary } from '../../../../node_modules/@lobehub/ui/es/hooks/useMarkdown/useMarkdownContent.mjs';

describe('findSafeBoundary', () => {
  it('stops before an unfinished inline formula in a markdown table', () => {
    const input = '| 输入 | 连续 \\(e_t^{(n)} 个词/token | 连续 \\(n\\) 个词/token |';
    const boundary = findSafeBoundary(input);

    expect(input.slice(0, boundary)).toBe('| 输入 | 连续 ');
    expect(input.slice(boundary)).toBe('\\(e_t^{(n)} 个词/token | 连续 \\(n\\) 个词/token |');
  });

  it('allows fully balanced inline formulas to be preprocessed', () => {
    const input = '| 输入 | 连续 \\(n\\) 个词/token |';

    expect(findSafeBoundary(input)).toBe(input.length);
  });

  it('ignores math markers inside an inline code span', () => {
    const input = 'Use `\\[` or `$$` in prose, then \\(n\\) renders as math.';

    expect(findSafeBoundary(input)).toBe(input.length);
  });

  it('stops at an inline code span that is still open', () => {
    const input = 'Use `open code \\(n\\) and more';
    const boundary = findSafeBoundary(input);

    expect(input.slice(0, boundary)).toBe('Use ');
    expect(input.slice(boundary)).toBe('`open code \\(n\\) and more');
  });

  it('does not treat currency values with a single dollar as unfinished math', () => {
    const input = 'The price is $100.';

    expect(findSafeBoundary(input)).toBe(input.length);
  });

  it('keeps formulas after a closed quadruple-backtick fence', () => {
    const input = [
      '````md',
      '$inside$',
      '\\(inside\\)',
      '```',
      'still code',
      '   ````\t',
      'After $a|b$ and \\(c|d\\).',
    ].join('\n');

    expect(findSafeBoundary(input)).toBe(input.length);
  });

  it('stops before an unclosed quadruple-backtick fence', () => {
    const fence = '````md\n$inside$\n\\(inside\\)\n```\n$a|b$';
    const input = `Before\n${fence}`;

    expect(findSafeBoundary(input)).toBe('Before\n'.length);
  });
});
