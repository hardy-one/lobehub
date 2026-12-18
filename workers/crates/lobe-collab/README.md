# lobe-collab

Editor-independent collaborative document engine for the native `lobe-worker` / `lobe-gateway`
(LOBE-622, spec §6.4). It replaces the server-side `headlessEditorWorker` (Lexical on Node) with a
pure-Rust library built on [`yrs`](https://docs.rs/yrs) (Yjs CRDT). The crate performs no database,
network or filesystem I/O and does not call Node/Lexical.

## Public API

Types and functions re-exported from the crate root:

- `CollabDoc` — Yjs CRDT document wrapper (`Doc` internally). Root shared type: a `Y.Text` named
  `markdown` whose string content is Canonical Markdown. Text offsets are **UTF-16 code units**
  (matching Yjs), and invalid offsets/ranges return `CollabError::OutOfBounds`.
  - `CollabDoc::new()`, `with_client_id(u64)`, `client_id() -> u64`
  - `from_update(&[u8])`, `from_updates(impl IntoIterator<Item = B: AsRef<[u8]>>)`
  - `apply_update(&[u8]) -> Result<ApplyOutcome, CollabError>` (`{ changed, was_empty }`)
  - `state_vector() -> Result<Vec<u8>, CollabError>` — canonical v1 state vector bytes
    (entries sorted by client; decodable by Yjs/yrs)
  - `diff_update_v1(&[u8] state_vector) -> Result<Vec<u8>, CollabError>` — two-step sync
    (peer sends its state vector, local returns the missing v1 update)
  - `state_update_v1() -> Result<Vec<u8>, CollabError>` — full state as one v1 update
  - `snapshot() -> Result<Vec<u8>, CollabError>` — deterministic compressed snapshot
  - `from_snapshot(&[u8]) -> Result<Self, CollabError>` — replay/validate a snapshot
  - `from_block_doc(&BlockDoc)`, `from_block_doc_with_client_id(u64, &BlockDoc)`
  - `from_markdown(&str)`, `from_markdown_with_client_id(u64, &str)`
  - `raw_markdown() -> Result<String, CollabError>` — raw `Y.Text` string
  - `to_block_doc() -> Result<BlockDoc, CollabError>` — project to Canonical Block JSON model
  - `to_markdown() -> Result<String, CollabError>` — project to stable Canonical Markdown
  - `insert_text(u32, &str)`, `delete_text(u32, u32)` — UTF-16 collaborative text edits
- `compress_updates(updates) -> Result<Vec<u8>, CollabError>` — applies many v1 updates (any order)
  and returns one deterministic snapshot.
- `BlockDoc`, `Block`, `ListItem`, `Inline`, `BLOCK_JSON_VERSION` — canonical document model.
  - `BlockDoc::{empty, new, from_json, from_json_bytes, to_json, to_json_bytes, normalize}`
  - `BlockDoc::{from_markdown, to_markdown}`
  - `parse_markdown(&str)` / `serialize_markdown(&BlockDoc)`
- `CollabError` — typed errors: `EmptyUpdate`, `DecodeUpdate`, `ApplyUpdate`, `DecodeStateVector`,
  `InvalidSnapshot`, `InvalidBlockJson`, `InvalidDocument`, `UnsupportedMarkdown`,
  `InvalidMarkdown`, `Transaction`, `OutOfBounds`.
- Constants: `CONTENT_ROOT` (`"markdown"`), `SNAPSHOT_MAGIC` (`"LCS1"`), `SNAPSHOT_VERSION` (`1`).

The API is a pure logic surface intended for later `lobe-worker` / gateway RPC wiring; it takes and
returns plain bytes and document structs.

## CRDT and sync behaviour

- **Updates**: lib0/yrs v1 encoding only (`yrs::Update::decode_v1`). Applying the same update twice
  is idempotent (`ApplyOutcome { changed: false, .. }`). Updates may arrive out of order; `yrs`
  buffers pending blocks until dependencies arrive and all replicas converge.
- **Two-step sync**: `state_vector()` -> peer passes it to `diff_update_v1(sv)` -> peer calls
  `apply_update(diff)`. `state_update_v1()` exports the full state for bootstrapping.
- **Empty document / no change**: a new document has raw text `""`, `BlockDoc::empty()`, state
  vector `[0]` and full state update `[0, 0]`; applying `[0, 0]` succeeds with
  `changed = false, was_empty = true`. A zero-length byte slice is `Err(EmptyUpdate)`.
- **Malformed input**: empty/truncated/garbage updates, invalid state vectors and corrupt snapshots
  return typed `Err(...)` values and never panic. Decoding/application of untrusted updates is
  guarded with `catch_unwind`; snapshot length fields are bounds-checked before slicing.
- **Snapshot compression** (`LCS1`, all lengths big-endian):

  ```text
  "LCS1" (4 bytes) | version u8 (= 1)
  | block_json_len u32 | normalized Block JSON bytes
  | sv_len u32 | sv_len * (client u64, clock u32)   (sorted by client)
  | update_len u32 | yjs full-state update v1 bytes
  ```

  The snapshot is deterministic for a given CRDT state/history: client entries and blocks are
  encoded in sorted client order and Block JSON is normalized. It is replayable via
  `from_snapshot`; loading verifies the state vector matches the embedded update and the projected
  Block JSON matches the embedded model. `from_snapshot` also restores full CRDT history, so later
  updates from other peers merge normally. Note: `from_block_doc` / `from_markdown` insert content
  under the new document's client id; two independently materialized documents therefore have
  different CRDT history/snapshots unless the same fixed client id is supplied (or both sides are
  loaded from the same updates/snapshot). Snapshot equality is guaranteed for the same update
  history or same client id + content.

## Canonical Block JSON

Schema version 1. Unknown fields and unknown node types are rejected. The serializer emits compact,
deterministic JSON with fixed field order.

```json
{
  "version": 1,
  "blocks": [
    {
      "type": "heading",
      "level": 2,
      "children": [
        { "type": "text", "text": "Title" },
        { "type": "strong", "children": [{ "type": "text", "text": "!" }] }
      ]
    },
    {
      "type": "paragraph",
      "children": [
        { "type": "text", "text": "see " },
        { "type": "link", "href": "https://example.com", "title": "Example",
          "children": [{ "type": "text", "text": "link" }] }
      ]
    }
  ]
}
```

### Block nodes (`type` values)

| `type` | Fields | Notes |
| --- | --- | --- |
| `paragraph` | `children: Inline[]` | Empty paragraphs are dropped during normalization. |
| `heading` | `level: 1..=6`, `children: Inline[]` | Invalid levels are rejected. Line breaks become spaces. |
| `bullet_list` | `items: ListItem[]` | Empty items/lists are dropped. |
| `ordered_list` | `start: u32`, `items: ListItem[]` | `start` defaults in Markdown to the first marker; canonical serializer writes `start`, `start+1`, ... |
| `code_block` | `language?: string`, `code: string` | Language is one trimmed token without backticks/whitespace; missing/empty is omitted. `code` preserves content (including trailing newlines). |
| `block_quote` | `children: Block[]` | Empty quotes are dropped. |
| `thematic_break` | — | Serialized as `---`. |

`ListItem` is `{ "children": Block[] }`; item children are blocks, so multi-paragraph items and
nested lists are represented directly. Empty list items are dropped.

### Inline nodes (`type` values)

| `type` | Fields | Notes |
| --- | --- | --- |
| `text` | `text: string` | Adjacent text nodes are merged; `\r\n`/`\r` normalize to `\n`; a newline in text is split into `text` + `break`. |
| `strong` | `children: Inline[]` | Serialized `**...**`. Empty wrappers are dropped. |
| `emphasis` | `children: Inline[]` | Serialized `*...*`. Empty wrappers are dropped. |
| `strikethrough` | `children: Inline[]` | Serialized `~~...~~`. |
| `code` | `text: string` | Inline code span; must be non-empty; newlines become spaces. Backtick fences grow past the longest run and pad when needed. |
| `link` | `href: string`, `title?: string`, `children: Inline[]` | `href` must not contain whitespace/control characters; `title` must not contain line breaks; empty title is omitted. Serialized `[children](href)` with `()\\` escaped. |
| `break` | — | Hard line break; serialized as `\` + newline. Leading/trailing breaks in a paragraph are trimmed. |

### Normalization rules

- `version` must be `1`.
- `paragraph`: newlines in text become `break`; leading/trailing `break`s trimmed; empty paragraph
  dropped.
- `heading`: level 1..6; `break` becomes a space; adjacent text merged.
- `text`: adjacent `text` nodes merged at every inline level; CRLF/CR normalized to LF.
- `code` inline: non-empty; newlines replaced by spaces.
- `code_block`: language trimmed, empty -> omitted, must be a single token without backticks;
  line endings normalized to LF.
- Lists: empty items dropped, lists with no remaining items dropped; `start` kept as given.
- `block_quote`: nested blocks normalized; empty quote dropped.
- Whitespace inside text is otherwise preserved; escaping happens at Markdown serialization.

## Canonical Markdown

Canonical Markdown is CommonMark (via `pulldown-cmark` with strikethrough enabled) restricted to the
model above and serialized deterministically:

- Blocks are separated by one blank line; a non-empty document ends with a single `\n`; empty
  document is `""`.
- Headings: ATX `#`..`######` + space. (Setext headings in input are accepted and normalized to ATX.)
- Paragraphs: inline content on one line; `break` is `\` + newline.
- Emphasis `*...*`, strong `**...**`, strikethrough `~~...~~`, inline code with backtick fencing.
- Links: inline `[text](href)` plus optional `"title"`; reference-style links in input are
  normalized to inline links.
- Bullet lists use `- `; ordered lists use `<number>. ` starting at `start`; item continuation
  lines are indented by the marker width; nested blocks in an item are separated by a blank line.
- Fenced code blocks use at least three backticks (one more than the longest backtick run inside),
  optional language on the opener, and a newline before the closing fence when content is non-empty.
  Indented code blocks in input become fenced blocks with no language.
- Blockquotes prefix each line with `> ` (empty lines become `>`); thematic break is `---`.
- Text escaping: backslash, `*`, `_`, `~`, backtick, `[`, `]`, `<`, `>`, `&` are backslash-escaped; at line start `# > - + =` are
  escaped, and ordered-list lookalikes (`1. ` / `1) `) get their punctuation escaped. All escaped
  text round-trips literally. Inline code pads with spaces around content when it starts/ends with
  a backtick, or starts and ends with spaces and is not all spaces.

### Supported / unsupported constructs

Supported blocks: paragraphs, ATX headings 1–6, bullet/ordered lists (nested, multi-block), fenced
and indented code blocks, blockquotes, thematic breaks. Supported inline: text, strong, emphasis,
strikethrough, inline code, inline links with optional title, hard line breaks. Soft line breaks in
input normalize to a space.

Unsupported (returns `CollabError::UnsupportedMarkdown` or is not given a dedicated node):

- Images (`![...](...)`) — `UnsupportedMarkdown`.
- Raw HTML blocks and inline HTML (`<div>`, `<span>`) — `UnsupportedMarkdown`.
- Tables — no table node; tables are not enabled in the parser and are read as plain paragraph text.
- Footnotes, math (`$...$`/`$$...$$`), task-list checkboxes, definition lists, GitHub blockquote
  alerts, heading attributes (`{#id .class}`) — no dedicated nodes; plain text unless explicitly
  rejected; heading attributes return `UnsupportedMarkdown`.
- Extra fenced-code info-string words after the first token are dropped (first token = language).
- Markdown syntax that cannot map to the model is normalized as described above (tight/loose list
  style is not preserved; soft wraps become spaces).

## Projection directions

| Direction | Behaviour | Losslessness |
| --- | --- | --- |
| `BlockDoc` -> Canonical Markdown | `BlockDoc::to_markdown` | Lossless for normalized supported models. |
| Canonical Markdown -> `BlockDoc` | `BlockDoc::from_markdown` | Lossless for canonical Markdown; non-canonical supported Markdown is normalized (see rules above). |
| `BlockDoc` -> `Y.Doc` | `CollabDoc::from_block_doc` serializes canonical Markdown and inserts it into root `Y.Text` `markdown` | Lossless for normalized models modulo the document's client id/history. |
| `Y.Doc` -> `BlockDoc` | `CollabDoc::to_block_doc` reads `Y.Text` and parses/normalizes it | Lossless for canonical Markdown; merged text that is non-canonical but supported is normalized; unsupported constructs return a typed error. |
| `Y.Doc` -> Canonical Markdown | `CollabDoc::to_markdown` = read -> parse/normalize -> serialize | Produces stable Markdown; raw `Y.Text` (`raw_markdown`) may still be non-canonical. |
| CRDT updates -> snapshot | `CollabDoc::snapshot` / `compress_updates` | Preserves CRDT history and logical content; deterministic for the same state/history. |

Concurrent text editing happens on the single `Y.Text` via UTF-16 offsets. After merging updates,
all replicas converge to the same raw Markdown; projecting it yields the same Block JSON and stable
Canonical Markdown.

## Baseline reference (old server headless editor, read-only)

Baseline checkout `/home/hardy/Workspace/LobeHub/lobehub` @ `5270b46b30a`:

- `apps/server/src/services/agentDocuments/headlessEditor.ts:84-142` — Node headless editor entry
  points (`createMarkdownEditorSnapshot`, `createAgentMarkdownSnapshot` with LiteXML/raw-JSON guards,
  `exportEditorDataSnapshot`, `applyLiteXMLOperations`) replaced by this crate's Markdown/Block
  projection and update APIs.
- `apps/server/src/services/agentDocuments/headlessEditorJobs.ts:88-107` — editor snapshot params
  (`AgentDocumentEditorSnapshot`, `LoadEditorStateParams`, LiteXML operations) driving our model.
- `apps/server/src/services/agentDocuments/headlessEditorJobs.ts:206-246` — Markdown -> editor
  snapshot and editorData -> Markdown/LiteXML conversions; `:305-329` job union and dispatcher.
- `apps/server/src/services/agentDocuments/contentFormat.ts:1-11` — `text/plain` raw-text document
  format guard (raw text documents are stored/read as plain Markdown in the native model).
- `apps/server/src/services/agentDocuments/index.ts:168-259` — `projectDocumentContent` and
  document export/read projection (content + editorData, fallback to Markdown, LiteXML export).
- `apps/server/src/services/agentDocuments/index.ts:647-...`, `:1052-...`, `:1099-...` — create/update
  paths calling `createAgentMarkdownSnapshot`, and LiteXML node-edit path calling
  `applyLiteXMLOperations`. Normalization and unsupported-input guards in this crate cover the
  Markdown write path; LiteXML node-id edits are not ported (see gaps).
- `apps/server/src/services/agentDocuments/index.projection.test.ts:44-78` — projection of stored
  `editorData`/content to Markdown in list/read paths; our `CollabDoc::to_block_doc` /
  `to_markdown` are the editor-free equivalent.
- `packages/editor-runtime/src/liteXMLBlockDiff.ts:8-24,216` — baseline LiteXML block shape and
  parser; `packages/editor-runtime/src/liteXMLEditPlan.ts:10-...`, `:40`, `:301` — LiteXML edit
  planning/validation; `packages/editor-runtime/src/alignLiteXMLBlocks.ts:53` — block id
  alignment. These use Lexical/LiteXML node ids and are intentionally not copied; the canonical
  model uses structural blocks without editor node ids.
- `packages/editor-runtime/src/EditorRuntime.ts:354-410` — baseline getPageContent/modifyNodes
  surface confirming read/write needs (Markdown/XML read, node edits).

## Known gaps / not done in this task

- No Tonic/gRPC service, `lobe-worker` integration, database persistence or network layer (pure
  library only; follow-up RPC task).
- No Lexical/LiteXML compatibility, node-id editing, review diffs or `modifyNodes` operation
  planning; the server should migrate callers to Block JSON / Markdown + CRDT updates.
- Rich editor nodes are not modeled: images, tables, charts, math, task lists, mentions, embeds,
  nested/rich lists, file attachments, or arbitrary Lexical state.
- Block structure is stored inside one `Y.Text` as canonical Markdown; there is no independent
  CRDT node map for block-level concurrent structural operations (concurrent text edits converge at
  character level, then project).
- Only lib0 v1 updates are accepted/exchanged (no v2 update encoding, no awareness/presence,
  undo/redo manager, subdocuments, or garbage-collection tuning beyond yrs defaults).
- Snapshot compression keeps a single full-state update and canonical Block JSON; it does not
  compact the per-client history beyond what yrs itself merges, and there is no delta-history or
  version timeline storage.
