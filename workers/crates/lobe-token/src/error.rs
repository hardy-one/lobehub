use thiserror::Error;

/// Errors returned by the token counting library.
#[derive(Debug, Clone, PartialEq, Eq, Error)]
pub enum TokenError {
    /// The model name has no OpenAI encoding mapping and no calibration rule.
    #[error("unknown model `{0}`: no OpenAI encoding or calibration rule is mapped for it")]
    UnknownModel(String),
    /// The model maps to an OpenAI tokenizer this crate does not support.
    #[error(
        "model `{model}` maps to unsupported tokenizer `{tokenizer}`; only o200k_base and cl100k_base are supported"
    )]
    UnsupportedTokenizer {
        /// Model name as given by the caller.
        model: String,
        /// Tokenizer the OpenAI mapping resolved to.
        tokenizer: String,
    },
    /// The encoding name is not one of the supported tiktoken encodings.
    #[error("unknown encoding `{0}`: expected `o200k_base` or `cl100k_base`")]
    UnknownEncoding(String),
    /// The underlying BPE ranks could not be loaded.
    #[error("failed to load encoding `{encoding}`: {message}")]
    EncodingLoad {
        /// Canonical encoding name.
        encoding: &'static str,
        /// Loader error message.
        message: String,
    },
}
