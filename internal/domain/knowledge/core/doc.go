// Package core contains the pure core layer of the knowledge bounded context.
//
// This package implements the pure-rule slice of knowledge core A and the
// pure attachment-resolution orchestration of knowledge core B:
//
//   - Lexical editor data validation, traversal, title-heading stripping and
//     markdown snapshot decision rules (editor_data.go)
//   - Structured JSON patch creation, application and size checks (json_diff.go)
//   - Document / file parent relationship guards (parent_guard.go)
//   - Per-document character limit rules and refusal error data (write_limit.go)
//   - File reference extraction from editor data (file_references.go)
//   - Markdown inline image extraction and resolution rules (inline_images.go)
//   - Parsed file document capping and page-wrapper stripping (parsed_file_cap.go)
//   - Attachment resolution orchestration behind lookup, URL and parser ports
//     (attachments.go)
//   - Audio/original-char metadata readers and file proxy URL rules
//     (attachment_metadata.go)
//
// The package is intentionally I/O-free: it must not import database, cache,
// queue, HTTP, or store packages. All storage and external lookups are
// represented by small interfaces implemented by later store/app layers.
package core
