use yrs::{ClientID, StateVector};

use crate::error::CollabError;
use crate::model::BlockDoc;

/// Magic prefix of a compressed lobe-collab snapshot (`LCS1`).
pub const SNAPSHOT_MAGIC: &[u8; 4] = b"LCS1";
/// Current snapshot container version.
pub const SNAPSHOT_VERSION: u8 = 1;

/// Encodes a state vector deterministically as canonical lib0 v1 bytes (entries sorted by client).
pub(crate) fn encode_state_vector_v1(sv: &StateVector) -> Vec<u8> {
    let mut entries: Vec<(u64, u32)> = sv
        .iter()
        .map(|(client, clock)| (client.get(), *clock))
        .collect();
    entries.sort_unstable();

    let mut out = Vec::new();
    encode_var_u64(&mut out, entries.len() as u64);
    for (client, clock) in entries {
        encode_var_u64(&mut out, client);
        encode_var_u64(&mut out, u64::from(clock));
    }
    out
}

/// Encodes the canonical snapshot container:
///
/// ```text
/// "LCS1" | version u8 = 1
/// | block_json_len u32 BE | block_json bytes
/// | sv_len u32 BE | (client u64 BE, clock u32 BE) * sv_len   (sorted by client)
/// | update_len u32 BE | yjs_state_update_v1 bytes
/// ```
pub(crate) fn encode_snapshot(
    doc: &BlockDoc,
    sv: &StateVector,
    update: &[u8],
) -> Result<Vec<u8>, CollabError> {
    let json = doc.to_json_bytes()?;
    let json_len = u32::try_from(json.len())
        .map_err(|_| CollabError::InvalidSnapshot("snapshot block json exceeds u32".to_string()))?;
    let update_len = u32::try_from(update.len())
        .map_err(|_| CollabError::InvalidSnapshot("snapshot update exceeds u32".to_string()))?;

    let mut entries: Vec<(u64, u32)> = sv
        .iter()
        .map(|(client, clock)| (client.get(), *clock))
        .collect();
    entries.sort_unstable();
    let sv_len = u32::try_from(entries.len()).map_err(|_| {
        CollabError::InvalidSnapshot("snapshot state vector exceeds u32".to_string())
    })?;

    let mut out = Vec::with_capacity(
        SNAPSHOT_MAGIC.len() + 1 + 4 + json.len() + 4 + entries.len() * 12 + 4 + update.len(),
    );
    out.extend_from_slice(SNAPSHOT_MAGIC);
    out.push(SNAPSHOT_VERSION);
    out.extend_from_slice(&json_len.to_be_bytes());
    out.extend_from_slice(&json);
    out.extend_from_slice(&sv_len.to_be_bytes());
    for (client, clock) in entries {
        out.extend_from_slice(&client.to_be_bytes());
        out.extend_from_slice(&clock.to_be_bytes());
    }
    out.extend_from_slice(&update_len.to_be_bytes());
    out.extend_from_slice(update);
    Ok(out)
}

pub(crate) struct SnapshotParts {
    pub block_doc: BlockDoc,
    pub state_vector: StateVector,
    pub update: Vec<u8>,
}

pub(crate) fn decode_snapshot(bytes: &[u8]) -> Result<SnapshotParts, CollabError> {
    let mut reader = Reader::new(bytes);
    if reader.take(SNAPSHOT_MAGIC.len())? != SNAPSHOT_MAGIC {
        return Err(CollabError::InvalidSnapshot(
            "bad snapshot magic (expected LCS1)".to_string(),
        ));
    }
    let version = reader.take(1)?[0];
    if version != SNAPSHOT_VERSION {
        return Err(CollabError::InvalidSnapshot(format!(
            "unsupported snapshot version {version}"
        )));
    }

    let json_len = reader.read_u32()? as usize;
    let json = reader.take(json_len)?;
    let block_doc = BlockDoc::from_json_bytes(json)
        .map_err(|err| CollabError::InvalidSnapshot(format!("invalid block json: {err}")))?;

    let sv_len = reader.read_u32()? as usize;
    if sv_len > reader.remaining() / 12 {
        return Err(CollabError::InvalidSnapshot(
            "state vector length exceeds snapshot payload".to_string(),
        ));
    }
    let mut state_vector = StateVector::default();
    for _ in 0..sv_len {
        let client = reader.read_u64()?;
        let clock = reader.read_u32()?;
        if client >> 53 != 0 {
            return Err(CollabError::InvalidSnapshot(format!(
                "state vector client id {client} exceeds the 53-bit Yjs range"
            )));
        }
        state_vector.set_max(ClientID::new(client), clock);
    }

    let update_len = reader.read_u32()? as usize;
    let update = reader.take(update_len)?.to_vec();
    if reader.remaining() != 0 {
        return Err(CollabError::InvalidSnapshot(
            "trailing bytes after snapshot payload".to_string(),
        ));
    }
    if update.is_empty() {
        return Err(CollabError::InvalidSnapshot(
            "snapshot has an empty state update".to_string(),
        ));
    }

    Ok(SnapshotParts {
        block_doc,
        state_vector,
        update,
    })
}

fn encode_var_u64(out: &mut Vec<u8>, mut value: u64) {
    loop {
        let byte = (value & 0x7f) as u8;
        value >>= 7;
        if value != 0 {
            out.push(byte | 0x80);
        } else {
            out.push(byte);
            break;
        }
    }
}

struct Reader<'a> {
    buf: &'a [u8],
    pos: usize,
}

impl<'a> Reader<'a> {
    fn new(buf: &'a [u8]) -> Self {
        Self { buf, pos: 0 }
    }

    fn remaining(&self) -> usize {
        self.buf.len() - self.pos
    }

    fn take(&mut self, len: usize) -> Result<&'a [u8], CollabError> {
        let end = self
            .pos
            .checked_add(len)
            .filter(|end| *end <= self.buf.len())
            .ok_or_else(|| CollabError::InvalidSnapshot("snapshot is truncated".to_string()))?;
        let slice = &self.buf[self.pos..end];
        self.pos = end;
        Ok(slice)
    }

    fn read_u32(&mut self) -> Result<u32, CollabError> {
        let bytes = self.take(4)?;
        Ok(u32::from_be_bytes([bytes[0], bytes[1], bytes[2], bytes[3]]))
    }

    fn read_u64(&mut self) -> Result<u64, CollabError> {
        let bytes = self.take(8)?;
        Ok(u64::from_be_bytes([
            bytes[0], bytes[1], bytes[2], bytes[3], bytes[4], bytes[5], bytes[6], bytes[7],
        ]))
    }
}
