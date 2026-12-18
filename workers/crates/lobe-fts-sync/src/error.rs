use thiserror::Error;

/// Errors returned by the full-text search sync crate.
#[derive(Debug, Error)]
pub enum FtsSyncError {
    #[error("invalid configuration: {0}")]
    Config(String),
    #[error("invalid argument: {0}")]
    InvalidArgument(String),
    #[error("postgres error: {0}")]
    Database(#[from] sqlx::Error),
    #[error("elasticsearch request failed: {0}")]
    Http(String),
    #[error("elasticsearch returned an invalid response: {0}")]
    InvalidResponse(String),
    #[error("document projection failed: {0}")]
    Projection(String),
    #[error("reindex failed: {0}")]
    Reindex(String),
    #[error("i/o error: {0}")]
    Io(#[from] std::io::Error),
}

pub type Result<T> = std::result::Result<T, FtsSyncError>;
