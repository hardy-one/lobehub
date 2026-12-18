use std::sync::OnceLock;

use tiktoken_rs::tokenizer::{get_tokenizer, Tokenizer};
use tiktoken_rs::CoreBPE;

use crate::error::TokenError;
use crate::TokenCount;

/// Claude calibration coefficient carried over from the TypeScript baseline
/// (`packages/token-estimator/src/calibration.ts:7-9`, `FAMILY_INPUT_TOKEN_RATIOS`
/// measured on 2026-11-28 over four days of text-only agent requests: Claude
/// ran 1.27-1.50, median 1.35).
///
/// The baseline ratio was measured against the `tokenx` estimate; applied here
/// to an `o200k_base` BPE count it stays an approximation and is always
/// flagged [`Accuracy::Estimated`], never billed as exact.
pub const CLAUDE_CALIBRATION_RATIO: f64 = 1.35;

/// Gemini calibration coefficient. The baseline measured Gemini at 0.82-1.0
/// (Close enough to keep the raw estimate; `packages/token-estimator/src/calibration.ts:1-6`),
/// so the coefficient is 1.0 while the result remains
/// [`Accuracy::Estimated`] because Gemini has no OpenAI encoding.
pub const GEMINI_CALIBRATION_RATIO: f64 = 1.0;

/// BPE encodings supported by this crate.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Encoding {
    /// OpenAI `o200k_base` (GPT-4o, GPT-4.1, GPT-5, o1/o3/o4 families).
    O200kBase,
    /// OpenAI `cl100k_base` (GPT-4, GPT-3.5 Turbo, `text-embedding-3-*`).
    Cl100kBase,
}

impl Encoding {
    /// Canonical tiktoken encoding name.
    pub const fn as_name(self) -> &'static str {
        match self {
            Self::O200kBase => "o200k_base",
            Self::Cl100kBase => "cl100k_base",
        }
    }

    /// Resolves an encoding from its canonical tiktoken name.
    ///
    /// Only `o200k_base` and `cl100k_base` are supported; anything else
    /// returns [`TokenError::UnknownEncoding`].
    pub fn from_name(name: &str) -> Result<Self, TokenError> {
        match name.trim().to_ascii_lowercase().as_str() {
            "o200k_base" => Ok(Self::O200kBase),
            "cl100k_base" => Ok(Self::Cl100kBase),
            other => Err(TokenError::UnknownEncoding(other.to_owned())),
        }
    }

    /// Returns the process-wide cached BPE for this encoding, loading it at most
    /// once through [`OnceLock`].
    pub(crate) fn bpe(self) -> Result<&'static CoreBPE, TokenError> {
        static O200K_BASE: OnceLock<Result<CoreBPE, String>> = OnceLock::new();
        static CL100K_BASE: OnceLock<Result<CoreBPE, String>> = OnceLock::new();

        let slot = match self {
            Self::O200kBase => {
                O200K_BASE.get_or_init(|| tiktoken_rs::o200k_base().map_err(|e| e.to_string()))
            }
            Self::Cl100kBase => {
                CL100K_BASE.get_or_init(|| tiktoken_rs::cl100k_base().map_err(|e| e.to_string()))
            }
        };

        slot.as_ref().map_err(|message| TokenError::EncodingLoad {
            encoding: self.as_name(),
            message: message.clone(),
        })
    }
}

/// Whether a count is exact or a calibrated estimate.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Accuracy {
    /// Exact BPE count using the model's own OpenAI encoding.
    Exact,
    /// Calibrated estimate: base BPE count multiplied by a documented family
    /// coefficient. Must not be presented as an exact count.
    Estimated,
}

/// How a model is counted: base encoding plus calibration rule.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct ModelResolution {
    /// Encoding used for the base BPE count.
    pub encoding: Encoding,
    /// Whether the final count is exact or estimated.
    pub accuracy: Accuracy,
    /// Coefficient applied to the base count (1.0 for exact counts).
    pub calibration_ratio: f64,
}

/// Resolves a model name to its counting rule.
///
/// Resolution order:
/// 1. Normalize the name: trim, lowercase, and drop an optional `provider/`
///    prefix (the segment after the last `/`).
/// 2. `claude*` -> calibrated `o200k_base` estimate with [`CLAUDE_CALIBRATION_RATIO`].
/// 3. `gemini*` -> calibrated `o200k_base` estimate with [`GEMINI_CALIBRATION_RATIO`].
/// 4. Otherwise use the official OpenAI model -> tokenizer mapping from
///    `tiktoken_rs::tokenizer::get_tokenizer`. Only `o200k_base` and
///    `cl100k_base` are supported; models mapped to another tokenizer (for
///    example `p50k_base` or `o200k_harmony`) return
///    [`TokenError::UnsupportedTokenizer`], and unknown names return
///    [`TokenError::UnknownModel`].
pub fn resolve_model(model: &str) -> Result<ModelResolution, TokenError> {
    let normalized = normalize_model(model);
    if normalized.is_empty() {
        return Err(TokenError::UnknownModel(model.to_owned()));
    }

    if normalized.starts_with("claude") {
        return Ok(ModelResolution {
            encoding: Encoding::O200kBase,
            accuracy: Accuracy::Estimated,
            calibration_ratio: CLAUDE_CALIBRATION_RATIO,
        });
    }

    if normalized.starts_with("gemini") {
        return Ok(ModelResolution {
            encoding: Encoding::O200kBase,
            accuracy: Accuracy::Estimated,
            calibration_ratio: GEMINI_CALIBRATION_RATIO,
        });
    }

    match get_tokenizer(&normalized) {
        Some(Tokenizer::O200kBase) => Ok(ModelResolution {
            encoding: Encoding::O200kBase,
            accuracy: Accuracy::Exact,
            calibration_ratio: 1.0,
        }),
        Some(Tokenizer::Cl100kBase) => Ok(ModelResolution {
            encoding: Encoding::Cl100kBase,
            accuracy: Accuracy::Exact,
            calibration_ratio: 1.0,
        }),
        Some(other) => Err(TokenError::UnsupportedTokenizer {
            model: model.to_owned(),
            tokenizer: tokenizer_label(other).to_owned(),
        }),
        None => Err(TokenError::UnknownModel(model.to_owned())),
    }
}

/// Readable tiktoken encoding name for a mapping result.
fn tokenizer_label(tokenizer: Tokenizer) -> &'static str {
    match tokenizer {
        Tokenizer::O200kBase => "o200k_base",
        Tokenizer::Cl100kBase => "cl100k_base",
        Tokenizer::O200kHarmony => "o200k_harmony",
        Tokenizer::P50kBase => "p50k_base",
        Tokenizer::R50kBase => "r50k_base",
        Tokenizer::P50kEdit => "p50k_edit",
        Tokenizer::Gpt2 => "gpt2",
    }
}

fn normalize_model(model: &str) -> String {
    let trimmed = model.trim().to_ascii_lowercase();
    match trimmed.rsplit_once('/') {
        Some((_, name)) => name.trim().to_owned(),
        None => trimmed,
    }
}

/// Counts `text` as ordinary text: special-token markers are encoded as plain
/// text instead of being interpreted as control tokens.
pub(crate) fn count_with_bpe(bpe: &CoreBPE, text: &str) -> usize {
    if text.is_empty() {
        return 0;
    }
    bpe.encode_ordinary(text).len()
}

pub(crate) fn apply_resolution(resolution: ModelResolution, base_tokens: usize) -> TokenCount {
    let tokens = match resolution.accuracy {
        Accuracy::Exact => base_tokens,
        Accuracy::Estimated => {
            let scaled = base_tokens as f64 * resolution.calibration_ratio;
            if scaled.is_finite() {
                scaled.round() as usize
            } else {
                base_tokens
            }
        }
    };

    TokenCount {
        tokens,
        base_tokens,
        encoding: resolution.encoding,
        accuracy: resolution.accuracy,
        calibration_ratio: resolution.calibration_ratio,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn bpe_singleton_is_shared_across_threads() {
        let main = Encoding::O200kBase.bpe().unwrap() as *const CoreBPE as usize;
        let handles: Vec<_> = (0..4)
            .map(|_| {
                std::thread::spawn(|| Encoding::O200kBase.bpe().unwrap() as *const CoreBPE as usize)
            })
            .collect();
        for handle in handles {
            assert_eq!(handle.join().unwrap(), main);
        }

        let main_chunked = Encoding::Cl100kBase.bpe().unwrap() as *const CoreBPE as usize;
        let handles: Vec<_> = (0..4)
            .map(|_| {
                std::thread::spawn(|| {
                    Encoding::Cl100kBase.bpe().unwrap() as *const CoreBPE as usize
                })
            })
            .collect();
        for handle in handles {
            assert_eq!(handle.join().unwrap(), main_chunked);
        }
    }

    #[test]
    fn normalization_strips_provider_prefix_and_case() {
        assert_eq!(normalize_model("  OpenAI/GPT-4o  "), "gpt-4o");
        assert_eq!(normalize_model("gpt-4o"), "gpt-4o");
        assert_eq!(normalize_model("gpt-4o/"), "");
    }
}
