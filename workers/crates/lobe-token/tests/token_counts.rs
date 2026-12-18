use std::thread;

use lobe_token::{
    count_tokens, count_tokens_batch, count_tokens_batch_detailed,
    count_tokens_batch_with_encoding, count_tokens_optional, count_tokens_with_encoding,
    resolve_model, Accuracy, Encoding, TokenCount, TokenError, CLAUDE_CALIBRATION_RATIO,
    GEMINI_CALIBRATION_RATIO,
};

/// (`text`, `o200k_base` count, `cl100k_base` count) pinned to the real
/// `tiktoken-rs` 0.12.1 output on this machine (rustc 1.99.1, 2026-12-19).
const PINNED_SAMPLES: &[(&str, usize, usize)] = &[
    ("", 0, 0),
    ("hello world", 2, 2),
    ("Hello, world!", 4, 4),
    ("你好，世界", 3, 6),
    ("🚀🔥", 3, 6),
    ("lobehub ", 4, 3),
    ("The quick brown fox jumps over the lazy dog.", 10, 10),
];

fn long_text() -> String {
    "lobehub ".repeat(1000)
}

#[test]
fn known_counts_are_pinned_to_real_tiktoken_output() {
    for &(text, o200k, cl100k) in PINNED_SAMPLES {
        assert_eq!(
            count_tokens_with_encoding(Encoding::O200kBase, text).unwrap(),
            o200k,
            "o200k_base count for {text:?}"
        );
        assert_eq!(
            count_tokens_with_encoding(Encoding::Cl100kBase, text).unwrap(),
            cl100k,
            "cl100k_base count for {text:?}"
        );
    }

    let long = long_text();
    assert_eq!(
        count_tokens_with_encoding(Encoding::O200kBase, &long).unwrap(),
        3001
    );
    assert_eq!(
        count_tokens_with_encoding(Encoding::Cl100kBase, &long).unwrap(),
        3000
    );
}

#[test]
fn empty_and_null_texts_count_as_zero() {
    for model in ["gpt-4o", "gpt-4", "claude-sonnet-4-5", "gemini-2.5-pro"] {
        let empty = count_tokens(model, "").unwrap();
        assert_eq!(empty.tokens, 0, "{model}");
        assert_eq!(empty.base_tokens, 0, "{model}");

        let null = count_tokens_optional(model, None).unwrap();
        assert_eq!(null.tokens, 0, "{model}");
        assert_eq!(null.tokens, empty.tokens, "{model}");

        let some_empty = count_tokens_optional(model, Some("")).unwrap();
        assert_eq!(some_empty.tokens, 0, "{model}");
    }

    // `None` still validates the model instead of short-circuiting.
    assert!(matches!(
        count_tokens_optional("not-a-model", None),
        Err(TokenError::UnknownModel(_))
    ));
}

#[test]
fn model_names_resolve_to_official_openai_encodings() {
    let o200k_models = [
        "gpt-4o",
        "gpt-4o-mini",
        "gpt-4.1",
        "gpt-5",
        "gpt-5-mini",
        "chatgpt-4o-latest",
        "o1",
        "o3",
        "o4-mini",
        "codex-mini-latest",
        "ft:gpt-4o:org:name:id",
        "OpenAI/GPT-4o",
    ];
    for model in o200k_models {
        let resolution = resolve_model(model).unwrap();
        assert_eq!(resolution.encoding, Encoding::O200kBase, "{model}");
        assert_eq!(resolution.accuracy, Accuracy::Exact, "{model}");
        assert_eq!(resolution.calibration_ratio, 1.0, "{model}");
    }

    let cl100k_models = [
        "gpt-4",
        "gpt-4-turbo",
        "gpt-4-0125-preview",
        "gpt-3.5-turbo",
        "text-embedding-3-small",
        "text-embedding-3-large",
        "text-embedding-ada-002",
    ];
    for model in cl100k_models {
        let resolution = resolve_model(model).unwrap();
        assert_eq!(resolution.encoding, Encoding::Cl100kBase, "{model}");
        assert_eq!(resolution.accuracy, Accuracy::Exact, "{model}");
        assert_eq!(resolution.calibration_ratio, 1.0, "{model}");
    }

    // Model-routed counts equal the explicit encoding counts for exact models.
    for &(text, o200k, cl100k) in PINNED_SAMPLES {
        assert_eq!(count_tokens("gpt-4o", text).unwrap().tokens, o200k);
        assert_eq!(count_tokens("gpt-4", text).unwrap().tokens, cl100k);
    }
}

#[test]
fn non_openai_models_use_documented_calibrated_estimates() {
    let claude = resolve_model("claude-sonnet-4-5").unwrap();
    assert_eq!(claude.encoding, Encoding::O200kBase);
    assert_eq!(claude.accuracy, Accuracy::Estimated);
    assert_eq!(claude.calibration_ratio, CLAUDE_CALIBRATION_RATIO);
    assert_eq!(claude.calibration_ratio, 1.35);

    for &(text, o200k, _) in PINNED_SAMPLES {
        let count = count_tokens("claude-sonnet-4-5", text).unwrap();
        assert!(count.is_estimate());
        assert_eq!(count.accuracy, Accuracy::Estimated);
        assert_eq!(count.encoding, Encoding::O200kBase);
        assert_eq!(count.calibration_ratio, 1.35);
        assert_eq!(count.base_tokens, o200k, "claude base for {text:?}");
        let expected = (o200k as f64 * 1.35).round() as usize;
        assert_eq!(count.tokens, expected, "claude estimate for {text:?}");
    }
    assert_eq!(
        count_tokens("claude-sonnet-4-5", "hello world")
            .unwrap()
            .tokens,
        3
    );

    let gemini = resolve_model("gemini-2.5-pro").unwrap();
    assert_eq!(gemini.encoding, Encoding::O200kBase);
    assert_eq!(gemini.accuracy, Accuracy::Estimated);
    assert_eq!(gemini.calibration_ratio, GEMINI_CALIBRATION_RATIO);
    assert_eq!(gemini.calibration_ratio, 1.0);

    let gemini_count = count_tokens("gemini-2.5-pro", "你好，世界").unwrap();
    assert!(gemini_count.is_estimate());
    assert_eq!(gemini_count.tokens, 3);
    assert_eq!(gemini_count.base_tokens, 3);
    assert_eq!(gemini_count.calibration_ratio, 1.0);

    let claude_estimate = TokenCount {
        tokens: 3,
        base_tokens: 2,
        encoding: Encoding::O200kBase,
        accuracy: Accuracy::Estimated,
        calibration_ratio: 1.35,
    };
    assert!(claude_estimate.is_estimate());
    assert!(!count_tokens("gpt-4o", "hello world").unwrap().is_estimate());
}

#[test]
fn unknown_models_and_encodings_return_explicit_errors() {
    let error = resolve_model("not-a-model").unwrap_err();
    assert!(matches!(&error, TokenError::UnknownModel(model) if model == "not-a-model"));
    assert!(error.to_string().contains("unknown model"));

    for (model, expected_tokenizer) in [
        ("text-davinci-003", "p50k_base"),
        ("gpt-oss-20b", "o200k_harmony"),
    ] {
        let error = resolve_model(model).unwrap_err();
        assert!(
            matches!(&error, TokenError::UnsupportedTokenizer { model: m, tokenizer } if m == model && tokenizer == expected_tokenizer),
            "unexpected error for {model}: {error:?}"
        );
        assert!(error
            .to_string()
            .contains("only o200k_base and cl100k_base"));
        assert!(error.to_string().contains(expected_tokenizer));
    }

    assert_eq!(
        count_tokens("not-a-model", "hello").unwrap_err(),
        TokenError::UnknownModel("not-a-model".to_owned())
    );

    assert_eq!(
        Encoding::from_name("o200k_base").unwrap(),
        Encoding::O200kBase
    );
    assert_eq!(
        Encoding::from_name(" CL100K_BASE ").unwrap(),
        Encoding::Cl100kBase
    );
    assert_eq!(
        Encoding::from_name("p50k_base").unwrap_err(),
        TokenError::UnknownEncoding("p50k_base".to_owned())
    );
}

#[test]
fn batch_counts_match_single_counts() {
    let mut texts: Vec<String> = PINNED_SAMPLES
        .iter()
        .map(|(text, _, _)| (*text).to_owned())
        .collect();
    texts.push(long_text());

    for model in ["gpt-4o", "gpt-4", "claude-sonnet-4-5", "gemini-2.5-pro"] {
        let batch = count_tokens_batch(model, &texts).unwrap();
        assert_eq!(batch.len(), texts.len(), "{model}");
        for (index, text) in texts.iter().enumerate() {
            let single = count_tokens(model, text).unwrap();
            assert_eq!(batch[index], single.tokens, "{model} item {index}");
        }

        let detailed = count_tokens_batch_detailed(model, &texts).unwrap();
        assert_eq!(
            detailed
                .iter()
                .map(|count| count.tokens)
                .collect::<Vec<_>>(),
            batch
        );
        let expect_estimate = model.starts_with("claude") || model.starts_with("gemini");
        assert!(detailed
            .iter()
            .all(|count| count.is_estimate() == expect_estimate));
    }

    assert!(count_tokens_batch("gpt-4o", &[]).unwrap().is_empty());
    assert!(count_tokens_batch_detailed("gpt-4o", &[])
        .unwrap()
        .is_empty());
    assert!(count_tokens_batch_with_encoding(Encoding::O200kBase, &[])
        .unwrap()
        .is_empty());

    let encoding_batch = count_tokens_batch_with_encoding(Encoding::Cl100kBase, &texts).unwrap();
    for (index, text) in texts.iter().enumerate() {
        assert_eq!(
            encoding_batch[index],
            count_tokens_with_encoding(Encoding::Cl100kBase, text).unwrap()
        );
    }
}

#[test]
fn batch_counts_are_thread_safe_and_consistent() {
    let texts: Vec<String> = (0..64)
        .map(|index| format!("hello 世界 🚀 {}", "lobehub ".repeat(index % 7)))
        .collect();
    let expected_o200k = count_tokens_batch("gpt-4o", &texts).unwrap();
    let expected_claude = count_tokens_batch("claude-sonnet-4-5", &texts).unwrap();

    let handles: Vec<_> = (0..8)
        .map(|_| {
            let texts = texts.clone();
            thread::spawn(move || count_tokens_batch("gpt-4o", &texts))
        })
        .collect();
    for handle in handles {
        assert_eq!(handle.join().unwrap().unwrap(), expected_o200k);
    }

    let handles: Vec<_> = (0..8)
        .map(|_| {
            let texts = texts.clone();
            thread::spawn(move || count_tokens_batch("claude-sonnet-4-5", &texts))
        })
        .collect();
    for handle in handles {
        assert_eq!(handle.join().unwrap().unwrap(), expected_claude);
    }
}
