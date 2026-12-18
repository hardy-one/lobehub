use std::collections::HashMap;
use std::io::{Cursor, Read};

use zip::ZipArchive;

use crate::error::ParseError;
use crate::types::{Format, ZipLimits};

/// Zip reader that enforces the structural budgets from [`ZipLimits`] before
/// and while inflating entries.
pub(crate) struct ZipBudget<'a> {
    archive: ZipArchive<Cursor<&'a [u8]>>,
    index: HashMap<String, usize>,
    limits: ZipLimits,
    actual_total: u64,
    format: Format,
}

impl<'a> ZipBudget<'a> {
    pub(crate) fn open(
        bytes: &'a [u8],
        format: Format,
        limits: &ZipLimits,
    ) -> Result<Self, ParseError> {
        let archive = ZipArchive::new(Cursor::new(bytes)).map_err(|err| ParseError::Corrupt {
            format,
            message: format!("invalid zip archive: {err}"),
        })?;
        let len = archive.len();
        if len > limits.max_entries {
            return Err(ParseError::ArchiveLimit {
                kind: "entries",
                limit: limits.max_entries as u64,
                actual: len as u64,
            });
        }

        let mut index = HashMap::with_capacity(len);
        for i in 0..len {
            if let Some(name) = archive.name_for_index(i) {
                index.insert(name.to_owned(), i);
            }
        }

        let mut zip = Self {
            archive,
            index,
            limits: limits.clone(),
            actual_total: 0,
            format,
        };

        // Declared sizes are validated before any entry is inflated.
        let mut declared_total: u64 = 0;
        for i in 0..zip.archive.len() {
            let file = zip
                .archive
                .by_index_raw(i)
                .map_err(|err| ParseError::Corrupt {
                    format,
                    message: format!("invalid zip entry {i}: {err}"),
                })?;
            if file.encrypted() {
                return Err(ParseError::Encrypted(format!(
                    "encrypted zip entry at index {i} cannot be read"
                )));
            }
            let size = file.size();
            if size > zip.limits.max_entry_bytes {
                return Err(ParseError::ArchiveLimit {
                    kind: "entry-bytes",
                    limit: zip.limits.max_entry_bytes,
                    actual: size,
                });
            }
            declared_total = declared_total.saturating_add(size);
            if declared_total > zip.limits.max_total_bytes {
                return Err(ParseError::ArchiveLimit {
                    kind: "total-bytes",
                    limit: zip.limits.max_total_bytes,
                    actual: declared_total,
                });
            }
        }
        zip.actual_total = 0;
        Ok(zip)
    }

    pub(crate) fn has(&self, name: &str) -> bool {
        self.index.contains_key(name)
    }

    pub(crate) fn names(&self) -> Vec<String> {
        let mut names: Vec<String> = self.index.keys().cloned().collect();
        names.sort();
        names
    }

    /// Read an entry if present. Returns `Ok(None)` when the entry does not exist.
    pub(crate) fn read(&mut self, name: &str) -> Result<Option<Vec<u8>>, ParseError> {
        let Some(&entry_index) = self.index.get(name) else {
            return Ok(None);
        };
        let limits = self.limits.clone();
        let format = self.format;

        let mut buf = Vec::new();
        let declared;
        {
            let file = self
                .archive
                .by_index(entry_index)
                .map_err(|err| ParseError::Corrupt {
                    format,
                    message: format!("cannot open zip entry {name}: {err}"),
                })?;
            if file.encrypted() {
                return Err(ParseError::Encrypted(format!(
                    "encrypted zip entry '{name}' cannot be read"
                )));
            }
            declared = file.size();
            let mut limited = file.take(limits.max_entry_bytes.saturating_add(1));
            limited
                .read_to_end(&mut buf)
                .map_err(|err| ParseError::Corrupt {
                    format,
                    message: format!("cannot inflate zip entry {name}: {err}"),
                })?;
        }

        if buf.len() as u64 > limits.max_entry_bytes {
            return Err(ParseError::ArchiveLimit {
                kind: "entry-bytes",
                limit: limits.max_entry_bytes,
                actual: buf.len() as u64,
            });
        }
        if buf.len() as u64 != declared {
            return Err(ParseError::Corrupt {
                format,
                message: format!(
                    "zip entry {name} size mismatch: declared {declared}, inflated {}",
                    buf.len()
                ),
            });
        }

        let actual_total = self
            .actual_total
            .saturating_add(u64::try_from(buf.len()).unwrap_or(u64::MAX));
        if actual_total > limits.max_total_bytes {
            return Err(ParseError::ArchiveLimit {
                kind: "total-bytes",
                limit: limits.max_total_bytes,
                actual: actual_total,
            });
        }
        self.actual_total = actual_total;
        Ok(Some(buf))
    }

    pub(crate) fn read_required(&mut self, name: &str) -> Result<Vec<u8>, ParseError> {
        self.read(name)?.ok_or_else(|| ParseError::Corrupt {
            format: self.format,
            message: format!("missing required zip entry '{name}'"),
        })
    }
}
