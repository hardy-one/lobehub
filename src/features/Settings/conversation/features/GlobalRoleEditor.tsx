'use client';

import type { IEditor } from '@lobehub/editor';
import { Editor, useEditor } from '@lobehub/editor/react';
import { ActionIcon, Block, Flexbox } from '@lobehub/ui';
import { CodeXmlIcon, LetterTextIcon } from 'lucide-react';
import type { FocusEvent } from 'react';
import { memo, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import CodeEditorPane from '@/components/CodeEditorPane';
import { createChatInputRichPlugins } from '@/features/ChatInput/InputEditor/plugins';
import { useLocalStorageState } from '@/hooks/useLocalStorageState';
import { EMPTY_EDITOR_STATE } from '@/libs/editor/constants';
import { installTableObserverTeardownFix } from '@/libs/editor/tableObserverTeardown';

type PromptEditorMode = 'source' | 'visual';

interface GlobalRoleEditorProps {
  ariaLabel: string;
  field: 'append' | 'prepend';
  onBlur: () => void;
  onChange: (markdown: string) => void;
  placeholder: string;
  value: string;
}

installTableObserverTeardownFix();

const MODE_STORAGE_KEY_PREFIX = 'settings-global-system-role-editor-mode';
const EMPTY_EDITOR_DOCUMENT = JSON.stringify(EMPTY_EDITOR_STATE);

const readMarkdown = (editor: IEditor) => {
  try {
    return String(editor.getDocument('markdown') ?? '');
  } catch {
    return undefined;
  }
};

const GlobalRoleEditor = memo<GlobalRoleEditorProps>(
  ({ ariaLabel, field, onBlur, onChange, placeholder, value }) => {
    const { t } = useTranslation('setting');
    const editor = useEditor();
    const [initialValue] = useState(value);
    const [storedMode, setMode] = useLocalStorageState<PromptEditorMode>(
      `${MODE_STORAGE_KEY_PREFIX}-${field}`,
      'visual',
    );
    const mode = storedMode === 'source' ? 'source' : 'visual';
    const [sourceMarkdown, setSourceMarkdown] = useState(value);
    const [editorReady, setEditorReady] = useState(false);
    const lastValueRef = useRef(value);
    const previousModeRef = useRef(mode);
    const programmaticMarkdownRef = useRef<string | undefined>(undefined);
    const pendingVisualDocumentRef = useRef<string | undefined>(undefined);
    const onChangeRef = useRef(onChange);
    onChangeRef.current = onChange;

    const initialContent = useMemo(
      () =>
        initialValue.trim()
          ? { content: initialValue, type: 'markdown' as const }
          : { content: EMPTY_EDITOR_STATE, type: 'json' as const },
      [initialValue],
    );
    const plugins = useMemo(() => createChatInputRichPlugins(), []);

    const setProgrammaticDocument = useCallback(
      (markdown: string, options?: { keepId?: boolean }) => {
        try {
          if (markdown.trim()) {
            if (options) {
              editor.setDocument('markdown', markdown, options);
            } else {
              editor.setDocument('markdown', markdown);
            }
            programmaticMarkdownRef.current = readMarkdown(editor) ?? markdown;
          } else {
            editor.setDocument('json', EMPTY_EDITOR_DOCUMENT);
            programmaticMarkdownRef.current = '';
          }
        } catch {
          programmaticMarkdownRef.current = undefined;
        }
      },
      [editor],
    );

    const syncSourceFromEditor = useCallback(() => {
      setSourceMarkdown(readMarkdown(editor) ?? value);
    }, [editor, value]);

    useEffect(() => {
      if (!editorReady || value === lastValueRef.current) return;

      lastValueRef.current = value;
      setSourceMarkdown(value);
      setProgrammaticDocument(value, { keepId: true });
    }, [editorReady, setProgrammaticDocument, value]);

    useEffect(() => {
      if (previousModeRef.current === mode) return;

      const previousMode = previousModeRef.current;
      previousModeRef.current = mode;

      if (mode === 'source') {
        syncSourceFromEditor();
        return;
      }

      if (previousMode === 'source') {
        lastValueRef.current = sourceMarkdown;
        if (editorReady) {
          setProgrammaticDocument(sourceMarkdown);
        } else {
          pendingVisualDocumentRef.current = sourceMarkdown;
        }
        onChangeRef.current(sourceMarkdown);
      }
    }, [editorReady, mode, setProgrammaticDocument, sourceMarkdown, syncSourceFromEditor]);

    const handleEditorInit = useCallback(() => {
      if (programmaticMarkdownRef.current === undefined) {
        programmaticMarkdownRef.current = readMarkdown(editor) ?? initialValue;
      }

      const pendingDocument = pendingVisualDocumentRef.current;
      if (pendingDocument !== undefined) {
        pendingVisualDocumentRef.current = undefined;
        setProgrammaticDocument(pendingDocument);
      }
      setEditorReady(true);
    }, [editor, initialValue, setProgrammaticDocument]);

    const handleTextChange = useCallback(() => {
      const markdown = readMarkdown(editor);
      if (markdown === undefined) return;

      const programmaticMarkdown = programmaticMarkdownRef.current;
      if (programmaticMarkdown !== undefined) {
        programmaticMarkdownRef.current = undefined;
        if (markdown === programmaticMarkdown) return;
      }

      if (markdown === lastValueRef.current) return;

      lastValueRef.current = markdown;
      setSourceMarkdown(markdown);
      onChangeRef.current(markdown);
    }, [editor]);

    const handleSourceChange = (markdown: string) => {
      setSourceMarkdown(markdown);
      if (markdown === lastValueRef.current) return;

      lastValueRef.current = markdown;
      onChangeRef.current(markdown);
    };

    const handleSourceBlur = (event: FocusEvent<HTMLDivElement>) => {
      const nextTarget = event.relatedTarget;
      if (nextTarget instanceof Node && event.currentTarget.contains(nextTarget)) return;

      onBlur();
    };

    return (
      <Flexbox
        aria-label={ariaLabel}
        data-testid={'global-role-editor'}
        gap={2}
        role={'group'}
        onClick={(event) => event.stopPropagation()}
      >
        <Flexbox horizontal gap={2} justify={'flex-end'}>
          <ActionIcon
            active={mode === 'visual'}
            aria-label={t('settingAgent.prompt.mode.visual')}
            aria-pressed={mode === 'visual'}
            icon={LetterTextIcon}
            size={'small'}
            title={t('settingAgent.prompt.mode.visual')}
            onClick={() => setMode('visual')}
          />
          <ActionIcon
            active={mode === 'source'}
            aria-label={t('settingAgent.prompt.mode.source')}
            aria-pressed={mode === 'source'}
            icon={CodeXmlIcon}
            size={'small'}
            title={t('settingAgent.prompt.mode.source')}
            onClick={() => setMode('source')}
          />
        </Flexbox>
        <Block padding={0} variant={'outlined'}>
          <div style={{ minHeight: 152 }} onClick={(event) => event.stopPropagation()}>
            <div hidden={mode !== 'visual'}>
              <Editor
                content={initialContent.content}
                editor={editor}
                lineEmptyPlaceholder={placeholder}
                placeholder={placeholder}
                plugins={plugins}
                style={{ minHeight: 144, paddingBlock: 4, paddingInline: 8 }}
                type={initialContent.type}
                onBlur={onBlur}
                onInit={handleEditorInit}
                onTextChange={handleTextChange}
              />
            </div>
            {mode === 'source' && (
              <div onBlurCapture={handleSourceBlur}>
                <CodeEditorPane
                  language={'markdown'}
                  style={{ minHeight: 152, backgroundColor: 'transparent' }}
                  value={sourceMarkdown}
                  onChange={handleSourceChange}
                />
              </div>
            )}
          </div>
        </Block>
      </Flexbox>
    );
  },
);

GlobalRoleEditor.displayName = 'GlobalRoleEditor';

export default GlobalRoleEditor;
