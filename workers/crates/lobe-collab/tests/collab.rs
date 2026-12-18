use lobe_collab::{
    compress_updates, parse_markdown, serialize_markdown, Block, BlockDoc, CollabDoc, CollabError,
    Inline, BLOCK_JSON_VERSION,
};

fn span(doc: &CollabDoc, before_sv: Vec<u8>) -> Vec<u8> {
    doc.diff_update_v1(&before_sv).expect("diff update")
}

fn sync_both(a: &CollabDoc, b: &CollabDoc) {
    let ua = a.diff_update_v1(&b.state_vector().unwrap()).unwrap();
    let ub = b.diff_update_v1(&a.state_vector().unwrap()).unwrap();
    b.apply_update(&ua).unwrap();
    a.apply_update(&ub).unwrap();
}

#[test]
fn empty_document_behaviour_is_explicit() {
    let doc = CollabDoc::with_client_id(1);
    assert_eq!(doc.raw_markdown().unwrap(), "");
    assert_eq!(doc.to_block_doc().unwrap(), BlockDoc::empty());
    assert_eq!(doc.to_markdown().unwrap(), "");

    let sv = doc.state_vector().unwrap();
    assert_eq!(sv, vec![0], "empty state vector encodes as zero entries");
    let update = doc.state_update_v1().unwrap();
    assert_eq!(update, vec![0, 0], "yrs empty v1 update");

    let restored = CollabDoc::from_update(&update).unwrap();
    assert_eq!(restored.to_block_doc().unwrap(), BlockDoc::empty());

    let snapshot = doc.snapshot().unwrap();
    assert_eq!(snapshot, doc.snapshot().unwrap());
    let from_snapshot = CollabDoc::from_snapshot(&snapshot).unwrap();
    assert_eq!(from_snapshot.to_block_doc().unwrap(), BlockDoc::empty());
    assert_eq!(from_snapshot.state_vector().unwrap(), sv);

    let outcome = doc.apply_update(&update).unwrap();
    assert!(!outcome.changed);
    assert!(outcome.was_empty);
}

#[test]
fn two_step_sync_and_idempotent_apply() {
    let alice = CollabDoc::with_client_id(1);
    alice.insert_text(0, "hello").unwrap();
    assert_eq!(alice.raw_markdown().unwrap(), "hello");

    let bob = CollabDoc::with_client_id(2);
    let bob_sv = bob.state_vector().unwrap();
    let diff = alice.diff_update_v1(&bob_sv).unwrap();
    let outcome = bob.apply_update(&diff).unwrap();
    assert!(outcome.changed);
    assert!(!outcome.was_empty);
    assert_eq!(bob.raw_markdown().unwrap(), "hello");

    let again = bob.apply_update(&diff).unwrap();
    assert!(!again.changed, "re-applying the same update is a no-op");

    bob.insert_text(5, " world").unwrap();
    let back = bob.diff_update_v1(&alice.state_vector().unwrap()).unwrap();
    let outcome = alice.apply_update(&back).unwrap();
    assert!(outcome.changed);
    assert_eq!(alice.raw_markdown().unwrap(), "hello world");
    assert!(!alice.apply_update(&back).unwrap().changed);

    assert_eq!(alice.state_vector().unwrap(), bob.state_vector().unwrap());
    assert_eq!(alice.snapshot().unwrap(), bob.snapshot().unwrap());
}

#[test]
fn concurrent_edits_converge_in_any_delivery_order() {
    let base = CollabDoc::from_markdown_with_client_id(1, "Hello world\n").unwrap();
    let base_update = base.state_update_v1().unwrap();

    let a = CollabDoc::with_client_id(2);
    let b = CollabDoc::with_client_id(3);
    a.apply_update(&base_update).unwrap();
    b.apply_update(&base_update).unwrap();

    let sv = a.state_vector().unwrap();
    a.insert_text(5, " brave").unwrap();
    let ua = span(&a, sv);

    let sv = b.state_vector().unwrap();
    b.delete_text(6, 5).unwrap();
    b.insert_text(6, "there").unwrap();
    let ub = span(&b, sv);

    // Reproduce delivery in both orders on fresh replicas.
    let first = CollabDoc::from_update(&base_update).unwrap();
    first.apply_update(&ua).unwrap();
    first.apply_update(&ub).unwrap();
    let second = CollabDoc::from_update(&base_update).unwrap();
    second.apply_update(&ub).unwrap();
    second.apply_update(&ua).unwrap();

    // And converge the two editors themselves.
    sync_both(&a, &b);

    let expected_raw = "Hello brave there\n";
    for doc in [&a, &b, &first, &second] {
        assert_eq!(doc.raw_markdown().unwrap(), expected_raw);
        let block_doc = doc.to_block_doc().unwrap();
        assert_eq!(block_doc, parse_markdown(expected_raw).unwrap());
        assert_eq!(doc.to_markdown().unwrap(), expected_raw);
    }
    let snapshot = a.snapshot().unwrap();
    for doc in [&b, &first, &second] {
        assert_eq!(doc.snapshot().unwrap(), snapshot);
    }
    let restored = CollabDoc::from_snapshot(&snapshot).unwrap();
    assert_eq!(restored.raw_markdown().unwrap(), expected_raw);
    assert_eq!(restored.state_vector().unwrap(), a.state_vector().unwrap());
}

#[test]
fn snapshot_compression_is_deterministic_and_replayable() {
    let doc = CollabDoc::with_client_id(7);
    let mut updates = Vec::new();

    let sv = doc.state_vector().unwrap();
    doc.insert_text(0, "# Notes\n\nCall ").unwrap();
    updates.push(span(&doc, sv));

    let sv = doc.state_vector().unwrap();
    doc.insert_text(14, "Alice").unwrap();
    updates.push(span(&doc, sv));

    let sv = doc.state_vector().unwrap();
    doc.insert_text(19, " about ").unwrap();
    doc.insert_text(26, "the **launch**").unwrap();
    updates.push(span(&doc, sv));

    let rebuilt = CollabDoc::from_updates(&updates).unwrap();
    assert_eq!(rebuilt.raw_markdown().unwrap(), doc.raw_markdown().unwrap());
    assert_eq!(rebuilt.snapshot().unwrap(), doc.snapshot().unwrap());

    let compressed = compress_updates(&updates).unwrap();
    assert_eq!(compressed, doc.snapshot().unwrap());
    assert_eq!(compressed, compress_updates(&updates).unwrap());

    // Out-of-order replay of the same update history produces the same snapshot.
    let reversed: Vec<&[u8]> = updates.iter().rev().map(Vec::as_slice).collect();
    let compressed_reversed = compress_updates(&reversed).unwrap();
    assert_eq!(compressed, compressed_reversed);

    let restored = CollabDoc::from_snapshot(&compressed).unwrap();
    assert_eq!(
        restored.raw_markdown().unwrap(),
        doc.raw_markdown().unwrap()
    );
    assert_eq!(
        restored.to_block_doc().unwrap(),
        doc.to_block_doc().unwrap()
    );
    assert_eq!(restored.to_markdown().unwrap(), doc.to_markdown().unwrap());
    assert_eq!(
        restored.state_vector().unwrap(),
        doc.state_vector().unwrap()
    );
    assert_eq!(restored.snapshot().unwrap(), compressed);

    // The compressed snapshot can still accept later updates from another peer.
    let other = CollabDoc::with_client_id(8);
    other.apply_update(&doc.state_update_v1().unwrap()).unwrap();
    other.insert_text(0, "> ").unwrap();
    let later = other
        .diff_update_v1(&restored.state_vector().unwrap())
        .unwrap();
    assert!(restored.apply_update(&later).unwrap().changed);
    assert_eq!(
        other.raw_markdown().unwrap(),
        restored.raw_markdown().unwrap()
    );
    assert_eq!(restored.snapshot().unwrap(), other.snapshot().unwrap());
}

#[test]
fn malformed_inputs_return_typed_errors_without_panicking() {
    let doc = CollabDoc::with_client_id(1);
    doc.insert_text(0, "content").unwrap();

    assert!(matches!(
        CollabDoc::new().apply_update(&[]),
        Err(CollabError::EmptyUpdate)
    ));
    assert!(matches!(
        CollabDoc::from_update(&[]),
        Err(CollabError::EmptyUpdate)
    ));

    let valid = doc.state_update_v1().unwrap();
    for cut in 1..valid.len() {
        let result = CollabDoc::new().apply_update(&valid[..cut]);
        assert!(
            matches!(result, Err(CollabError::DecodeUpdate(_))),
            "truncated update at byte {cut} must be a typed decode error, got {result:?}"
        );
    }

    let malformed: &[&[u8]] = &[
        &[0xff],
        &[0x80, 0x80, 0x80],
        &[0xff; 16],
        &[0x01, 0xff, 0xff, 0xff, 0x7f],
        &[0x02, 0x00, 0x80, 0x00],
    ];
    for bytes in malformed {
        let result = CollabDoc::new().apply_update(bytes);
        assert!(
            result.is_err(),
            "malformed update {bytes:?} must fail, got {result:?}"
        );
    }

    assert!(matches!(
        doc.diff_update_v1(&[]),
        Err(CollabError::DecodeStateVector(_))
    ));
    let bad_sv: &[&[u8]] = &[
        &[0xff],
        &[0x01, 0x05],
        &[0xff, 0xff, 0xff, 0xff, 0x0f],
        &[0x02, 0x01, 0x00, 0x02],
    ];
    for bytes in bad_sv {
        let result = doc.diff_update_v1(bytes);
        assert!(
            matches!(result, Err(CollabError::DecodeStateVector(_))),
            "malformed state vector {bytes:?} must fail, got {result:?}"
        );
    }

    let snapshot = doc.snapshot().unwrap();
    assert!(matches!(
        CollabDoc::from_snapshot(&[]),
        Err(CollabError::InvalidSnapshot(_))
    ));
    assert!(matches!(
        CollabDoc::from_snapshot(b"XXXX"),
        Err(CollabError::InvalidSnapshot(_))
    ));
    for cut in 0..snapshot.len() {
        let result = CollabDoc::from_snapshot(&snapshot[..cut]);
        assert!(
            matches!(result, Err(CollabError::InvalidSnapshot(_))),
            "truncated snapshot at byte {cut} must be invalid, got {result:?}"
        );
    }
    let mut bad_version = snapshot.clone();
    bad_version[4] = 99;
    assert!(matches!(
        CollabDoc::from_snapshot(&bad_version),
        Err(CollabError::InvalidSnapshot(_))
    ));
    let mut trailing = snapshot.clone();
    trailing.push(0);
    assert!(matches!(
        CollabDoc::from_snapshot(&trailing),
        Err(CollabError::InvalidSnapshot(_))
    ));

    // Inconsistent snapshot: block json says "X" while the embedded Yjs update says "content".
    let mut mismatched = snapshot.clone();
    let json_len =
        u32::from_be_bytes([snapshot[5], snapshot[6], snapshot[7], snapshot[8]]) as usize;
    let json_start = 9;
    let json_slice = &mut mismatched[json_start..json_start + json_len];
    let needle = b"content";
    let position = json_slice
        .windows(needle.len())
        .position(|window| window == needle)
        .expect("block json contains content");
    json_slice[position] = b'X';
    assert!(matches!(
        CollabDoc::from_snapshot(&mismatched),
        Err(CollabError::InvalidSnapshot(_))
    ));
}

#[test]
fn text_offsets_are_utf16_and_bounds_are_checked() {
    let doc = CollabDoc::with_client_id(1);
    doc.insert_text(0, "hi 😀 there\n").unwrap();
    // "hi " = 3 UTF-16 units, emoji = 2 units (offsets 3..5), " there" starts at 5.
    assert!(matches!(
        doc.insert_text(4, "x"),
        Err(CollabError::OutOfBounds { .. })
    ));
    assert_eq!(doc.raw_markdown().unwrap(), "hi 😀 there\n");
    doc.insert_text(5, "!").unwrap();
    assert_eq!(doc.raw_markdown().unwrap(), "hi 😀! there\n");
    assert!(matches!(
        doc.delete_text(4, 2),
        Err(CollabError::OutOfBounds { .. })
    ));
    assert!(matches!(
        doc.delete_text(100, 1),
        Err(CollabError::OutOfBounds { .. })
    ));
    doc.delete_text(3, 2).unwrap();
    assert_eq!(doc.raw_markdown().unwrap(), "hi ! there\n");
    doc.delete_text(3, 0).unwrap();
    assert_eq!(doc.raw_markdown().unwrap(), "hi ! there\n");
}

#[test]
fn block_json_schema_validation_and_normalization() {
    let doc = BlockDoc::from_json(
        r#"{"version":1,"blocks":[{"type":"paragraph","children":[{"type":"text","text":"a"},{"type":"text","text":"b"}]}]}"#,
    )
    .unwrap();
    assert_eq!(
        doc,
        BlockDoc::new(vec![Block::Paragraph {
            children: vec![Inline::Text {
                text: "ab".to_string()
            }]
        }])
        .unwrap()
    );

    let newline_doc = BlockDoc::new(vec![Block::Paragraph {
        children: vec![Inline::Text {
            text: "a\nb".to_string(),
        }],
    }])
    .unwrap();
    assert_eq!(
        newline_doc.blocks,
        vec![Block::Paragraph {
            children: vec![
                Inline::Text {
                    text: "a".to_string()
                },
                Inline::Break,
                Inline::Text {
                    text: "b".to_string()
                },
            ]
        }]
    );

    assert!(matches!(
        BlockDoc::from_json(r#"{"version":2,"blocks":[]}"#),
        Err(CollabError::InvalidDocument(_))
    ));
    assert!(matches!(
        BlockDoc::from_json(r#"{"version":1,"blocks":[],"extra":true}"#),
        Err(CollabError::InvalidBlockJson(_))
    ));
    assert!(matches!(
        BlockDoc::from_json(r#"{"version":1,"blocks":[{"type":"unknown"}]}"#),
        Err(CollabError::InvalidBlockJson(_))
    ));
    assert!(matches!(
        BlockDoc::from_json(
            r#"{"version":1,"blocks":[{"type":"heading","level":7,"children":[]}]}"#
        ),
        Err(CollabError::InvalidDocument(_))
    ));

    let mut doc = BlockDoc::empty();
    assert_eq!(doc.version, BLOCK_JSON_VERSION);
    assert_eq!(doc.to_json().unwrap(), r#"{"version":1,"blocks":[]}"#);
    doc.blocks.push(Block::Paragraph {
        children: vec![Inline::Text {
            text: "stable".to_string(),
        }],
    });
    assert_eq!(
        doc.to_json().unwrap(),
        r#"{"version":1,"blocks":[{"type":"paragraph","children":[{"type":"text","text":"stable"}]}]}"#
    );
}

fn sample_doc() -> BlockDoc {
    BlockDoc::new(vec![
        Block::Heading {
            level: 1,
            children: vec![Inline::Text {
                text: "Title".to_string(),
            }],
        },
        Block::Paragraph {
            children: vec![
                Inline::Text {
                    text: "A ".to_string(),
                },
                Inline::Strong {
                    children: vec![Inline::Text {
                        text: "bold".to_string(),
                    }],
                },
                Inline::Text {
                    text: " and ".to_string(),
                },
                Inline::Emphasis {
                    children: vec![Inline::Text {
                        text: "italic".to_string(),
                    }],
                },
                Inline::Text {
                    text: " and ".to_string(),
                },
                Inline::Strikethrough {
                    children: vec![Inline::Text {
                        text: "gone".to_string(),
                    }],
                },
                Inline::Text {
                    text: " with ".to_string(),
                },
                Inline::Code {
                    text: "code".to_string(),
                },
                Inline::Text {
                    text: " and ".to_string(),
                },
                Inline::Link {
                    href: "https://example.com/a_(b)".to_string(),
                    title: Some("Example".to_string()),
                    children: vec![Inline::Text {
                        text: "link".to_string(),
                    }],
                },
                Inline::Break,
                Inline::Text {
                    text: "second line".to_string(),
                },
            ],
        },
        Block::BlockQuote {
            children: vec![
                Block::Paragraph {
                    children: vec![Inline::Text {
                        text: "quoted".to_string(),
                    }],
                },
                Block::Paragraph {
                    children: vec![Inline::Text {
                        text: "again".to_string(),
                    }],
                },
            ],
        },
        Block::BulletList {
            items: vec![
                lobe_collab::ListItem {
                    children: vec![Block::Paragraph {
                        children: vec![Inline::Text {
                            text: "one".to_string(),
                        }],
                    }],
                },
                lobe_collab::ListItem {
                    children: vec![
                        Block::Paragraph {
                            children: vec![Inline::Text {
                                text: "two".to_string(),
                            }],
                        },
                        Block::BulletList {
                            items: vec![lobe_collab::ListItem {
                                children: vec![Block::Paragraph {
                                    children: vec![Inline::Text {
                                        text: "nested".to_string(),
                                    }],
                                }],
                            }],
                        },
                    ],
                },
            ],
        },
        Block::OrderedList {
            start: 3,
            items: vec![
                lobe_collab::ListItem {
                    children: vec![Block::Paragraph {
                        children: vec![Inline::Text {
                            text: "third".to_string(),
                        }],
                    }],
                },
                lobe_collab::ListItem {
                    children: vec![Block::Paragraph {
                        children: vec![Inline::Text {
                            text: "fourth".to_string(),
                        }],
                    }],
                },
            ],
        },
        Block::CodeBlock {
            language: Some("rust".to_string()),
            code: "fn main() {\n    println!(\"hi\");\n}".to_string(),
        },
        Block::ThematicBreak,
        Block::Heading {
            level: 2,
            children: vec![Inline::Text {
                text: "Second".to_string(),
            }],
        },
    ])
    .unwrap()
}

#[test]
fn block_doc_markdown_round_trip_for_supported_model() {
    let doc = sample_doc();
    let markdown = doc.to_markdown().unwrap();
    let reparsed = BlockDoc::from_markdown(&markdown).unwrap();
    assert_eq!(reparsed, doc);
    assert_eq!(reparsed.to_markdown().unwrap(), markdown);
    assert_eq!(parse_markdown(&markdown).unwrap(), doc);
    assert_eq!(serialize_markdown(&doc).unwrap(), markdown);

    // JSON round-trip is also lossless.
    let json = doc.to_json().unwrap();
    assert_eq!(BlockDoc::from_json(&json).unwrap(), doc);
    assert_eq!(doc.to_json().unwrap(), json);
}

#[test]
fn markdown_canonicalization_and_escaping() {
    let doc = sample_doc();
    let markdown = doc.to_markdown().unwrap();
    assert!(markdown.starts_with("# Title\n\n"));
    assert!(markdown.contains("**bold**"));
    assert!(markdown.contains("*italic*"));
    assert!(markdown.contains("~~gone~~"));
    assert!(markdown.contains("`code`"));
    assert!(markdown.contains("\\\nsecond line"));
    assert!(markdown.contains("> quoted\n>\n> again"));
    assert!(markdown.contains("- one\n- two\n\n  - nested"));
    assert!(markdown.contains("3. third\n4. fourth"));
    assert!(markdown.contains("```rust\nfn main()"));
    assert!(markdown.contains("\n---\n"));

    // Escaped text characters and block markers round-trip literally.
    let literal = BlockDoc::new(vec![Block::Paragraph {
        children: vec![
            Inline::Text {
                text: "# not a heading 1. not a list - not a bullet".to_string(),
            },
            Inline::Text {
                text: " *raw* _raw_ ~~raw~~ `raw` [raw] <raw> & raw".to_string(),
            },
        ],
    }])
    .unwrap();
    let md = literal.to_markdown().unwrap();
    let reparsed = BlockDoc::from_markdown(&md).unwrap();
    assert_eq!(reparsed, literal);
    assert_eq!(reparsed.to_markdown().unwrap(), md);

    // Numeric ordered-marker lookalikes are escaped at line start only.
    let ordered_literal = BlockDoc::new(vec![Block::Paragraph {
        children: vec![Inline::Text {
            text: "1. not a list".to_string(),
        }],
    }])
    .unwrap();
    let md = ordered_literal.to_markdown().unwrap();
    assert!(md.starts_with("1\\. not a list"));
    assert_eq!(BlockDoc::from_markdown(&md).unwrap(), ordered_literal);
}

#[test]
fn markdown_code_and_inline_edge_cases_round_trip() {
    let doc = BlockDoc::new(vec![
        Block::Paragraph {
            children: vec![
                Inline::Code {
                    text: "a`b".to_string(),
                },
                Inline::Text {
                    text: " ".to_string(),
                },
                Inline::Code {
                    text: "`edge`".to_string(),
                },
                Inline::Text {
                    text: " ".to_string(),
                },
                Inline::Code {
                    text: " spaced ".to_string(),
                },
                Inline::Text {
                    text: " ".to_string(),
                },
                Inline::Code {
                    text: "   ".to_string(),
                },
            ],
        },
        Block::CodeBlock {
            language: None,
            code: String::new(),
        },
        Block::CodeBlock {
            language: Some("txt".to_string()),
            code: "trailing\n".to_string(),
        },
        Block::CodeBlock {
            language: None,
            code: "```\ninside fence\n````".to_string(),
        },
        Block::BlockQuote {
            children: vec![
                Block::Paragraph {
                    children: vec![Inline::Text {
                        text: "line".to_string(),
                    }],
                },
                Block::ThematicBreak,
            ],
        },
        Block::Heading {
            level: 6,
            children: vec![Inline::Text {
                text: "H6".to_string(),
            }],
        },
    ])
    .unwrap();

    let md = doc.to_markdown().unwrap();
    let reparsed = BlockDoc::from_markdown(&md).unwrap();
    assert_eq!(reparsed, doc, "markdown was:\n{md}");
    assert_eq!(reparsed.to_markdown().unwrap(), md);
}

#[test]
fn markdown_rejects_unsupported_constructs() {
    let image = BlockDoc::from_markdown("![alt](image.png)");
    assert!(matches!(image, Err(CollabError::UnsupportedMarkdown(_))));

    let html = BlockDoc::from_markdown("<div>raw</div>");
    assert!(matches!(html, Err(CollabError::UnsupportedMarkdown(_))));

    let inline_html = BlockDoc::from_markdown("hello <span>world</span>");
    assert!(matches!(
        inline_html,
        Err(CollabError::UnsupportedMarkdown(_))
    ));
}

#[test]
fn y_doc_projects_to_and_from_canonical_models() {
    let doc = sample_doc();
    let canonical_md = doc.to_markdown().unwrap();
    let collab = CollabDoc::from_block_doc(&doc).unwrap();
    assert_eq!(collab.raw_markdown().unwrap(), canonical_md);
    assert_eq!(collab.to_block_doc().unwrap(), doc);
    assert_eq!(collab.to_markdown().unwrap(), canonical_md);
    assert_eq!(
        collab.to_block_doc().unwrap().to_json().unwrap(),
        doc.to_json().unwrap()
    );

    let from_md = CollabDoc::from_markdown(&canonical_md).unwrap();
    assert_eq!(from_md.to_block_doc().unwrap(), doc);
    assert_eq!(from_md.to_markdown().unwrap(), canonical_md);

    // The same client id plus the same materialized content yields byte-identical snapshots.
    let collab_a = CollabDoc::from_block_doc_with_client_id(11, &doc).unwrap();
    let collab_b = CollabDoc::from_markdown_with_client_id(11, &canonical_md).unwrap();
    let snapshot = collab_a.snapshot().unwrap();
    assert_eq!(snapshot, collab_b.snapshot().unwrap());

    let restored = CollabDoc::from_snapshot(&snapshot).unwrap();
    assert_eq!(restored.to_block_doc().unwrap(), doc);
    assert_eq!(restored.to_markdown().unwrap(), canonical_md);
    assert_eq!(restored.snapshot().unwrap(), snapshot);
}

#[test]
fn concurrent_text_edits_project_after_merge() {
    let base = CollabDoc::from_markdown_with_client_id(1, "# Doc\n\nHello world\n").unwrap();
    let base_update = base.state_update_v1().unwrap();
    let a = CollabDoc::with_client_id(2);
    let b = CollabDoc::with_client_id(3);
    a.apply_update(&base_update).unwrap();
    b.apply_update(&base_update).unwrap();

    a.insert_text(12, " brave").unwrap();
    b.delete_text(13, 5).unwrap();
    b.insert_text(13, "there").unwrap();

    sync_both(&a, &b);
    assert_eq!(a.raw_markdown().unwrap(), "# Doc\n\nHello brave there\n");
    assert_eq!(b.raw_markdown().unwrap(), "# Doc\n\nHello brave there\n");

    let block_doc = a.to_block_doc().unwrap();
    assert_eq!(
        block_doc,
        BlockDoc::new(vec![
            Block::Heading {
                level: 1,
                children: vec![Inline::Text {
                    text: "Doc".to_string()
                }],
            },
            Block::Paragraph {
                children: vec![Inline::Text {
                    text: "Hello brave there".to_string()
                }],
            },
        ])
        .unwrap()
    );
    assert_eq!(a.to_markdown().unwrap(), "# Doc\n\nHello brave there\n");
    assert_eq!(a.to_block_doc().unwrap(), b.to_block_doc().unwrap());
    assert_eq!(a.snapshot().unwrap(), b.snapshot().unwrap());

    // Projecting the merged document back into a new Y.Doc is stable.
    let rematerialized = CollabDoc::from_block_doc(&block_doc).unwrap();
    assert_eq!(
        rematerialized.raw_markdown().unwrap(),
        a.to_markdown().unwrap()
    );
    assert_eq!(rematerialized.to_block_doc().unwrap(), block_doc);
}
