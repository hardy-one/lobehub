import remarkGfm from 'remark-gfm';
import remarkHtml from 'remark-html';
import remarkParse from 'remark-parse';
import { unified } from 'unified';
import { describe, expect, it } from 'vitest';

import { remarkUnreferencedFootnotes } from './remarkUnreferencedFootnotes';

interface ProcessedMarkdown {
  file: any;
  html: string;
  tree: any;
}

const processMarkdown = (markdown: string, footnoteLinks?: Record<string, unknown>) => {
  let result: ProcessedMarkdown | undefined;

  const file = unified()
    .use(remarkParse)
    .use(remarkGfm)
    .use(() => (_tree, file) => {
      if (footnoteLinks) file.data.footnoteLinks = { ...footnoteLinks };
    })
    .use(remarkUnreferencedFootnotes)
    .use(() => (tree, file) => {
      result = { file, html: '', tree };
    })
    .use(remarkHtml)
    .processSync(markdown);

  if (!result) throw new Error('The capture plugin did not run');
  return { ...result, html: String(file) };
};

const collectNodeTypes = (node: any): string[] => [
  node.type,
  ...(node.children ?? []).flatMap((child: any) => collectNodeTypes(child)),
];

const collectText = (node: any): string =>
  `${node.value ?? ''}${(node.children ?? []).map(collectText).join('')}`;

const getFootnoteIds = (html: string) => html.match(/<li id="[^"]*fn-\d+"/g) ?? [];

const getFootnoteRefs = (html: string) => html.match(/data-footnote-ref/g) ?? [];

const linkedFootnotes = {
  '1': { alt: 'One', title: 'One', url: 'https://one.example' },
  '2': { alt: 'Two', title: 'Two', url: 'https://two.example' },
  '3': { alt: 'Three', title: 'Three', url: 'https://three.example' },
};

describe('remarkUnreferencedFootnotes', () => {
  it('turns unreferenced footnote definitions into one ordered list at their original position', () => {
    const { file, tree } = processMarkdown(
      [
        '参考：',
        '',
        '[^1]: [One](https://one.example)',
        '[^2]: [Two](https://two.example)',
        '[^3]: [Three](https://three.example)',
      ].join('\n'),
      linkedFootnotes,
    );

    expect(tree.children.map((node: any) => node.type)).toEqual(['paragraph', 'list']);
    expect(tree.children.some((node: any) => node.type === 'footnoteDefinition')).toBe(false);

    const list = tree.children[1];
    expect(list).toMatchObject({ ordered: true, spread: false, type: 'list' });
    expect(list.children).toHaveLength(3);
    expect(list.children.map((item: any) => item.children[0].children[0].url)).toEqual([
      'https://one.example',
      'https://two.example',
      'https://three.example',
    ]);
    expect(file.data.footnoteLinks).toEqual({});
  });

  it('preserves inline markup in list items', () => {
    const { tree } = processMarkdown(
      ['[^1]: **bold** [link](https://example.com)', '[^2]: inline `code`'].join('\n'),
    );

    const list = tree.children[0];
    expect(list.children).toHaveLength(2);
    expect(list.children[0].children[0].children.map((node: any) => node.type)).toEqual([
      'strong',
      'text',
      'link',
    ]);
    expect(list.children[1].children[0].children.map((node: any) => node.type)).toEqual([
      'text',
      'inlineCode',
    ]);
  });

  it('keeps referenced definitions and only removes replaced links from mixed footnotes', () => {
    const { file, tree } = processMarkdown(
      [
        '正文引用[^1]。',
        '',
        '[^1]: [One](https://one.example)',
        '[^2]: [Two](https://two.example)',
        '[^3]: [Three](https://three.example)',
      ].join('\n'),
      linkedFootnotes,
    );

    expect(tree.children.map((node: any) => node.type)).toEqual([
      'paragraph',
      'footnoteDefinition',
      'list',
    ]);
    expect(tree.children[1].identifier).toBe('1');
    expect(tree.children[2].children).toHaveLength(2);
    expect(file.data.footnoteLinks).toEqual({ '1': linkedFootnotes['1'] });
  });

  it('collects references nested in blockquotes and list items', () => {
    const { tree } = processMarkdown(
      [
        '- list item[^1]',
        '> quote[^2]',
        '',
        '[^1]: [One](https://one.example)',
        '[^2]: [Two](https://two.example)',
      ].join('\n'),
    );

    const identifiers = tree.children
      .filter((node: any) => node.type === 'footnoteDefinition')
      .map((node: any) => node.identifier);
    expect(identifiers).toEqual(['1', '2']);
    expect(tree.children.some((node: any) => node.type === 'list' && node.ordered)).toBe(false);
  });

  it('leaves footnote-like text in inline code and fenced code untouched', () => {
    const { file, tree } = processMarkdown(
      [
        '`[^1]: inline [One](https://one.example)`',
        '',
        '```md',
        '[^2]: fenced [Two](https://two.example)',
        '```',
      ].join('\n'),
      linkedFootnotes,
    );

    expect(tree.children.map((node: any) => node.type)).toEqual(['paragraph', 'code']);
    expect(tree.children[0].children[0]).toMatchObject({
      type: 'inlineCode',
      value: '[^1]: inline [One](https://one.example)',
    });
    expect(tree.children[1]).toMatchObject({
      type: 'code',
      value: '[^2]: fenced [Two](https://two.example)',
    });
    expect(file.data.footnoteLinks).toEqual(linkedFootnotes);
  });

  it('does not require file.data.footnoteLinks', () => {
    expect(() => processMarkdown('[^1]: [One](https://one.example)')).not.toThrow();
  });

  it('turns a self-referencing definition into a list without leaving a dead footnote link', () => {
    const { html, tree } = processMarkdown('[^1]: see [^1] and [One](https://one.example)');

    expect(tree.children).toHaveLength(1);
    expect(tree.children[0]).toMatchObject({ ordered: true, type: 'list' });
    expect(tree.children[0].children).toHaveLength(1);
    expect(collectNodeTypes(tree.children[0])).not.toContain('footnoteReference');
    expect(collectText(tree.children[0])).toContain('see [^1] and');
    expect(JSON.stringify(tree.children[0])).toContain('https://one.example');
    expect(html).toContain('<a href="https://one.example">One</a>');
    expect(html).not.toContain('user-content-fn-');
    expect(html).not.toContain('class="footnotes"');
  });

  it('turns a mutually referencing cycle into list items without dead footnote links', () => {
    const { html, tree } = processMarkdown(['[^1]: see [^2]', '[^2]: see [^1]'].join('\n'));

    expect(tree.children).toHaveLength(1);
    expect(tree.children[0]).toMatchObject({ ordered: true, type: 'list' });
    expect(tree.children[0].children).toHaveLength(2);
    expect(collectNodeTypes(tree.children[0])).not.toContain('footnoteReference');
    expect(collectText(tree.children[0])).toContain('see [^2]');
    expect(collectText(tree.children[0])).toContain('see [^1]');
    expect(html).not.toContain('user-content-fn-');
    expect(html).not.toContain('class="footnotes"');
  });

  it('keeps transitively referenced definitions and converts only unreachable ones', () => {
    const { html, tree } = processMarkdown(
      [
        '正文引用[^1]。',
        '',
        '[^1]: 见 [^2]',
        '[^2]: [Two](https://two.example)',
        '[^3]: [Three](https://three.example)',
      ].join('\n'),
    );

    expect(tree.children.map((node: any) => node.type)).toEqual([
      'paragraph',
      'footnoteDefinition',
      'footnoteDefinition',
      'list',
    ]);
    expect(tree.children[1].identifier).toBe('1');
    expect(tree.children[2].identifier).toBe('2');
    expect(tree.children[3].children).toHaveLength(1);
    expect(JSON.stringify(tree.children[3])).toContain('https://three.example');
    expect(JSON.stringify(tree.children[3])).not.toContain('https://two.example');
    expect(collectNodeTypes(tree.children[3])).not.toContain('footnoteReference');
    expect(getFootnoteIds(html)).toHaveLength(2);
    expect(getFootnoteRefs(html)).toHaveLength(2);
    expect(html).toContain('class="footnotes"');
    expect(html).toContain('href="https://two.example"');
    expect(html).toContain('href="https://three.example"');
  });

  it('turns references inside a converted unreferenced definition into plain text', () => {
    const { html, tree } = processMarkdown(
      ['正文引用[^1]。', '', '[^1]: 已引用', '[^3]: 未引用，引用了 [^1]'].join('\n'),
    );

    expect(tree.children.map((node: any) => node.type)).toEqual([
      'paragraph',
      'footnoteDefinition',
      'list',
    ]);
    const list = tree.children[2];
    expect(list.children).toHaveLength(1);
    expect(collectNodeTypes(list)).not.toContain('footnoteReference');
    expect(collectText(list)).toContain('未引用，引用了 [^1]');
    expect(getFootnoteIds(html)).toHaveLength(1);
    expect(getFootnoteRefs(html)).toHaveLength(1);
    expect(html).not.toContain('fn-3');
    expect(html).not.toContain('fnref-3');
    expect(html).not.toContain('fnref-1-2');
  });
});
