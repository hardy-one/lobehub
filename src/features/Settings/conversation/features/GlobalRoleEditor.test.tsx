/**
 * @vitest-environment happy-dom
 */
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { EMPTY_EDITOR_STATE } from '@/libs/editor/constants';

import GlobalRoleEditor from './GlobalRoleEditor';

const editorProps = vi.hoisted(() => ({
  last: undefined as any,
}));
const codeEditorProps = vi.hoisted(() => ({
  last: undefined as any,
}));
const editorInstances = vi.hoisted(() => [] as any[]);
const createEditorInstanceMock = vi.hoisted(() => vi.fn());

vi.mock('@lobehub/editor/react', async () => {
  const React = await import('react');

  return {
    Editor: vi.fn((props: any) => {
      editorProps.last = props;
      return <div data-testid={'global-role-rich-editor'} />;
    }),
    useEditor: () => React.useMemo(() => createEditorInstanceMock(), []),
  };
});

vi.mock('@/components/CodeEditorPane', () => ({
  default: vi.fn((props: any) => {
    codeEditorProps.last = props;

    return (
      <textarea
        data-testid={'global-role-source-editor'}
        value={props.value}
        onChange={(event) => props.onChange(event.target.value)}
      />
    );
  }),
}));

vi.mock('@/features/ChatInput/InputEditor/plugins', () => ({
  createChatInputRichPlugins: () => [],
}));

vi.mock('@/libs/editor/tableObserverTeardown', () => ({
  installTableObserverTeardownFix: vi.fn(),
}));

const renderEditor = (
  value = '',
  onChange = vi.fn(),
  onBlur = vi.fn(),
  field: 'append' | 'prepend' = 'prepend',
) =>
  render(
    <GlobalRoleEditor
      ariaLabel={'Prepend instructions'}
      field={field}
      placeholder={'Enter instructions'}
      value={value}
      onBlur={onBlur}
      onChange={onChange}
    />,
  );

const expectNoEmptyMarkdownDocument = (editor: any) => {
  const markdownCalls = editor.setDocument.mock.calls.filter(
    ([format]: [string]) => format === 'markdown',
  );
  for (const [, markdown] of markdownCalls) {
    expect(String(markdown).trim()).not.toBe('');
  }
};

describe('GlobalRoleEditor', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
    editorInstances.length = 0;
    editorProps.last = undefined;
    codeEditorProps.last = undefined;

    createEditorInstanceMock.mockImplementation(() => {
      const documents = { markdown: '' };
      const editor = {
        documents,
        getDocument: vi.fn((format: 'markdown') => documents[format]),
        setDocument: vi.fn((format: 'json' | 'markdown', value: unknown) => {
          if (format === 'markdown') {
            documents.markdown = String(value ?? '');
            return;
          }

          JSON.parse(String(value));
          documents.markdown = '';
        }),
      };

      editorInstances.push(editor);
      return editor;
    });
  });

  it('creates one editor instance and reuses it for Editor and document updates', async () => {
    const { rerender } = renderEditor('');

    expect(createEditorInstanceMock).toHaveBeenCalledTimes(1);
    expect(editorInstances).toHaveLength(1);

    const editor = editorInstances[0];
    expect(editorProps.last?.editor).toBe(editor);

    act(() => editorProps.last?.onInit());
    rerender(
      <GlobalRoleEditor
        ariaLabel={'Prepend instructions'}
        field={'prepend'}
        placeholder={'Enter instructions'}
        value={'# External'}
        onBlur={vi.fn()}
        onChange={vi.fn()}
      />,
    );

    await waitFor(() =>
      expect(editor.setDocument).toHaveBeenCalledWith('markdown', '# External', { keepId: true }),
    );
    expect(createEditorInstanceMock).toHaveBeenCalledTimes(1);
    expect(editorInstances).toHaveLength(1);
  });

  it('passes non-empty initial Markdown content through the initial Editor props', () => {
    renderEditor('# Initial instructions');

    expect(editorProps.last).toMatchObject({
      content: '# Initial instructions',
      type: 'markdown',
    });

    act(() => editorProps.last?.onInit());
    expect(editorInstances[0].setDocument).not.toHaveBeenCalled();
  });

  it('uses a childful JSON empty state without calling setDocument on initial empty mount', () => {
    renderEditor('');

    expect(editorProps.last?.content).toEqual(EMPTY_EDITOR_STATE);
    expect(editorProps.last?.type).toBe('json');

    act(() => editorProps.last?.onInit());

    expect(editorInstances[0].setDocument).not.toHaveBeenCalled();
    expectNoEmptyMarkdownDocument(editorInstances[0]);
  });

  it('uses the JSON empty state when an external non-empty value becomes empty', async () => {
    const { rerender } = renderEditor('Existing instructions');
    const editor = editorInstances[0];

    act(() => editorProps.last?.onInit());
    editor.setDocument.mockClear();

    rerender(
      <GlobalRoleEditor
        ariaLabel={'Prepend instructions'}
        field={'prepend'}
        placeholder={'Enter instructions'}
        value={''}
        onBlur={vi.fn()}
        onChange={vi.fn()}
      />,
    );

    await waitFor(() =>
      expect(editor.setDocument).toHaveBeenCalledWith('json', JSON.stringify(EMPTY_EDITOR_STATE)),
    );

    const emptyDocument = JSON.parse(editor.setDocument.mock.calls.at(-1)[1]);
    expect(emptyDocument.root.children).toHaveLength(1);
    expectNoEmptyMarkdownDocument(editor);
  });

  it('reads visual edits once, deduplicates them, and ignores the initial document callback', () => {
    const onChange = vi.fn();
    renderEditor('# Initial', onChange);
    const editor = editorInstances[0];

    act(() => editorProps.last?.onInit());
    editor.documents.markdown = '# Initial';
    act(() => editorProps.last?.onTextChange(editor));
    expect(onChange).not.toHaveBeenCalled();

    editor.documents.markdown = '# User edit';
    act(() => editorProps.last?.onTextChange(editor));
    act(() => editorProps.last?.onTextChange(editor));

    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange).toHaveBeenCalledWith('# User edit');
  });

  it('suppresses delayed callbacks after an external value is written to the editor', async () => {
    const onChange = vi.fn();
    const { rerender } = renderEditor('# First', onChange);
    const editor = editorInstances[0];

    act(() => editorProps.last?.onInit());
    rerender(
      <GlobalRoleEditor
        ariaLabel={'Prepend instructions'}
        field={'prepend'}
        placeholder={'Enter instructions'}
        value={'# Server update'}
        onBlur={vi.fn()}
        onChange={onChange}
      />,
    );

    await waitFor(() =>
      expect(editor.setDocument).toHaveBeenCalledWith('markdown', '# Server update', {
        keepId: true,
      }),
    );

    act(() => editorProps.last?.onTextChange(editor));
    expect(onChange).not.toHaveBeenCalled();
  });

  it('preserves raw Markdown source edits and writes them back when returning to visual mode', async () => {
    const onChange = vi.fn();
    renderEditor('# Initial', onChange);
    const editor = editorInstances[0];

    act(() => editorProps.last?.onInit());
    editor.documents.markdown = '# Initial';
    fireEvent.click(screen.getByRole('button', { name: 'settingAgent.prompt.mode.source' }));

    const sourceEditor = await screen.findByTestId('global-role-source-editor');
    expect(sourceEditor).toHaveValue('# Initial');
    expect(codeEditorProps.last?.language).toBe('markdown');

    const rawMarkdown = '  # Updated  \n\nKeep **raw** formatting.  \n';
    fireEvent.change(sourceEditor, { target: { value: rawMarkdown } });

    expect(onChange).toHaveBeenCalledWith(rawMarkdown);
    expect(sourceEditor).toHaveValue(rawMarkdown);

    editor.setDocument.mockClear();
    fireEvent.click(screen.getByRole('button', { name: 'settingAgent.prompt.mode.visual' }));

    await waitFor(() => expect(editor.setDocument).toHaveBeenCalledWith('markdown', rawMarkdown));
    expect(onChange).toHaveBeenLastCalledWith(rawMarkdown);
  });

  it('uses a childful JSON empty state when source content is cleared before returning to visual', async () => {
    renderEditor('Existing instructions');
    const editor = editorInstances[0];

    act(() => editorProps.last?.onInit());
    editor.documents.markdown = 'Existing instructions';
    fireEvent.click(screen.getByRole('button', { name: 'settingAgent.prompt.mode.source' }));

    const sourceEditor = await screen.findByTestId('global-role-source-editor');
    fireEvent.change(sourceEditor, { target: { value: '   \n' } });
    editor.setDocument.mockClear();

    fireEvent.click(screen.getByRole('button', { name: 'settingAgent.prompt.mode.visual' }));

    await waitFor(() =>
      expect(editor.setDocument).toHaveBeenCalledWith('json', JSON.stringify(EMPTY_EDITOR_STATE)),
    );
    const emptyDocument = JSON.parse(editor.setDocument.mock.calls.at(-1)[1]);
    expect(emptyDocument.root.children).toHaveLength(1);
    expectNoEmptyMarkdownDocument(editor);
  });

  it('persists independent mode choices and stops click propagation', async () => {
    const onWrapperClick = vi.fn();

    render(
      <div onClick={onWrapperClick}>
        <GlobalRoleEditor
          ariaLabel={'Prepend instructions'}
          field={'prepend'}
          placeholder={'Prepend placeholder'}
          value={''}
          onBlur={vi.fn()}
          onChange={vi.fn()}
        />
        <GlobalRoleEditor
          ariaLabel={'Append instructions'}
          field={'append'}
          placeholder={'Append placeholder'}
          value={''}
          onBlur={vi.fn()}
          onChange={vi.fn()}
        />
      </div>,
    );

    const prepend = screen.getByRole('group', { name: 'Prepend instructions' });
    const append = screen.getByRole('group', { name: 'Append instructions' });

    fireEvent.click(
      within(prepend).getByRole('button', { name: 'settingAgent.prompt.mode.source' }),
    );

    expect(
      within(prepend).getByRole('button', { name: 'settingAgent.prompt.mode.source' }),
    ).toHaveAttribute('aria-pressed', 'true');
    expect(
      within(append).getByRole('button', { name: 'settingAgent.prompt.mode.visual' }),
    ).toHaveAttribute('aria-pressed', 'true');
    expect(localStorage.getItem('settings-global-system-role-editor-mode-prepend')).toBe(
      '"source"',
    );
    expect(localStorage.getItem('settings-global-system-role-editor-mode-append')).toBeNull();
    expect(onWrapperClick).not.toHaveBeenCalled();
  });

  it('triggers blur saving for visual and source editors', async () => {
    const visualOnBlur = vi.fn();
    const visualView = renderEditor('', vi.fn(), visualOnBlur);

    act(() => editorProps.last?.onBlur());
    expect(visualOnBlur).toHaveBeenCalledTimes(1);
    visualView.unmount();

    const sourceOnBlur = vi.fn();
    renderEditor('', vi.fn(), sourceOnBlur);
    fireEvent.click(screen.getByRole('button', { name: 'settingAgent.prompt.mode.source' }));

    fireEvent.blur(await screen.findByTestId('global-role-source-editor'));
    expect(sourceOnBlur).toHaveBeenCalledTimes(1);
  });
});
