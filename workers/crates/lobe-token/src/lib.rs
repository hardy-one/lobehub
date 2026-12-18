//! BPE token counting for the native LobeHub worker.
//!
//! OpenAI-family models are counted exactly with `tiktoken-rs` encodings
//! (`o200k_base`, `cl100k_base`). Claude and Gemini have no public OpenAI
//! encoding, so they use a deterministic calibrated estimate: a base BPE count
//! multiplied by a documented family coefficient, flagged with
//! [`Accuracy::Estimated`].
//!
//! Loaded encoders are cached process-wide in [`std::sync::OnceLock`] slots and
//! are safe to share across threads. Lookups take no locks after the first
//! load.
//!
//! # Examples
//!
//! ```
//! use lobe_token::{count_tokens, count_tokens_batch, Accuracy};
//!
//! let exact = count_tokens("gpt-4o", "hello world").unwrap();
//! assert_eq!(exact.accuracy, Accuracy::Exact);
//!
//! let estimate = count_tokens("claude-sonnet-4-5", "hello world").unwrap();
//! assert_eq!(estimate.accuracy, Accuracy::Estimated);
//! assert!(estimate.is_estimate());
//!
//! let batch = count_tokens_batch("gpt-4o", &["hello".to_string(), "world".to_string()]).unwrap();
//! assert_eq!(batch.len(), 2);
//! ```
//!
//! Reference baseline: `packages/token-estimator/src/text.ts:62-66` (tokenx
//! heuristic estimate) and `packages/token-estimator/src/calibration.ts:7-9`
//! (`FAMILY_INPUT_TOKEN_RATIOS`, Claude 1.35).

mod encoding;
mod error;

pub use encoding::{
    resolve_model, Accuracy, Encoding, ModelResolution, CLAUDE_CALIBRATION_RATIO,
    GEMINI_CALIBRATION_RATIO,
};
pub use error::TokenError;

use encoding::{apply_resolution, count_with_bpe};

/// Result of counting one text for a model.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct TokenCount {
    /// Final token count for the requested model.
    pub tokens: usize,
    /// Raw BPE count before calibration (equal to `tokens` for exact counts).
    pub base_tokens: usize,
    /// Encoding used for the base BPE count.
    pub encoding: Encoding,
    /// Whether `tokens` is an exact count or a calibrated estimate.
    pub accuracy: Accuracy,
    /// Calibration coefficient applied to `base_tokens` (1.0 for exact counts).
    pub calibration_ratio: f64,
}

impl TokenCount {
    /// Returns `true` when the count is a calibrated estimate rather than an exact count.
    pub const fn is_estimate(&self) -> bool {
        matches!(self.accuracy, Accuracy::Estimated)
    }
}

/// Counts one text for `model`.
///
/// OpenAI models resolve to their official encoding and return an
/// [`Accuracy::Exact`] count. Claude and Gemini resolve to a calibrated
/// `o200k_base` estimate flagged as [`Accuracy::Estimated`]. Unknown models
/// return [`TokenError::UnknownModel`].
pub fn count_tokens(model: &str, text: &str) -> Result<TokenCount, TokenError> {
    count_tokens_optional(model, Some(text))
}

/// Counts an optional text for `model`.
///
/// `None` and empty strings both carry zero tokens. The model is still
/// validated, so an unknown model returns an error even for `None`.
pub fn count_tokens_optional(model: &str, text: Option<&str>) -> Result<TokenCount, TokenError> {
    let resolution = resolve_model(model)?;
    let base_tokens = match text {
        Some(text) if !text.is_empty() => count_with_bpe(resolution.encoding.bpe()?, text),
        _ => 0,
    };
    Ok(apply_resolution(resolution, base_tokens))
}

/// Counts every text in `texts` for `model`, reusing one loaded encoder.
///
/// The returned vector has the same length and order as `texts`; each value
/// equals [`count_tokens`] of the matching text. For estimated models the
/// calibration coefficient is applied to each item.
pub fn count_tokens_batch(model: &str, texts: &[String]) -> Result<Vec<usize>, TokenError> {
    Ok(count_tokens_batch_detailed(model, texts)?
        .into_iter()
        .map(|count| count.tokens)
        .collect())
}

/// Like [`count_tokens_batch`], but returns the full [`TokenCount`] for each
/// text so callers can inspect the encoding and estimate marker.
pub fn count_tokens_batch_detailed(
    model: &str,
    texts: &[String],
) -> Result<Vec<TokenCount>, TokenError> {
    let resolution = resolve_model(model)?;
    if texts.is_empty() {
        return Ok(Vec::new());
    }
    let bpe = resolution.encoding.bpe()?;
    Ok(texts
        .iter()
        .map(|text| apply_resolution(resolution, count_with_bpe(bpe, text)))
        .collect())
}

/// Counts one text with an explicitly chosen encoding, bypassing model
/// resolution and calibration.
pub fn count_tokens_with_encoding(encoding: Encoding, text: &str) -> Result<usize, TokenError> {
    if text.is_empty() {
        return Ok(0);
    }
    Ok(count_with_bpe(encoding.bpe()?, text))
}

/// Counts every text with an explicitly chosen encoding, reusing one loaded
/// encoder.
pub fn count_tokens_batch_with_encoding(
    encoding: Encoding,
    texts: &[String],
) -> Result<Vec<usize>, TokenError> {
    if texts.is_empty() {
        return Ok(Vec::new());
    }
    let bpe = encoding.bpe()?;
    Ok(texts.iter().map(|text| count_with_bpe(bpe, text)).collect())
}
