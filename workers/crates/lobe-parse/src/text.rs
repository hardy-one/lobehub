/// Decode plain text bytes using the same BOM/heuristic rules as the baseline
/// `TextLoader` (`packages/file-loaders/src/loaders/text/index.ts:19-44` and
/// `packages/utils/src/detectUtf16.ts`).
pub(crate) fn decode_text(bytes: &[u8]) -> String {
    if bytes.starts_with(&[0xFF, 0xFE]) {
        return decode_utf16(&bytes[2..], true);
    }
    if bytes.starts_with(&[0xFE, 0xFF]) {
        return decode_utf16(&bytes[2..], false);
    }
    if bytes.starts_with(&[0xEF, 0xBB, 0xBF]) {
        return String::from_utf8_lossy(&bytes[3..]).into_owned();
    }
    match detect_utf16_no_bom(bytes) {
        Some(true) => decode_utf16(bytes, true),
        Some(false) => decode_utf16(bytes, false),
        None => String::from_utf8_lossy(bytes).into_owned(),
    }
}

fn decode_utf16(bytes: &[u8], little_endian: bool) -> String {
    let (pairs, _) = bytes.as_chunks::<2>();
    let units: Vec<u16> = pairs
        .iter()
        .map(|pair| {
            if little_endian {
                u16::from_le_bytes(*pair)
            } else {
                u16::from_be_bytes(*pair)
            }
        })
        .collect();
    String::from_utf16_lossy(&units)
}

/// Mirrors `detectUtf16NoBom` from `packages/utils/src/detectUtf16.ts`:
/// sample the first 512 bytes and count ASCII-shaped code unit pairs.
fn detect_utf16_no_bom(bytes: &[u8]) -> Option<bool> {
    const SAMPLE_BYTES: usize = 512;
    const THRESHOLD: f64 = 0.3;

    let sample = &bytes[..bytes.len().min(SAMPLE_BYTES)];
    if sample.len() < 4 || !sample.len().is_multiple_of(2) {
        return None;
    }

    let mut le_pairs = 0usize;
    let mut be_pairs = 0usize;
    let (sample_pairs, _) = sample.as_chunks::<2>();
    let total_pairs = sample_pairs.len();

    for pair in sample_pairs {
        let lo = pair[0];
        let hi = pair[1];
        if hi == 0x00 && lo != 0x00 {
            le_pairs += 1;
        } else if lo == 0x00 && hi != 0x00 {
            be_pairs += 1;
        }
    }

    if le_pairs > be_pairs && le_pairs as f64 / total_pairs as f64 >= THRESHOLD {
        return Some(true);
    }
    if be_pairs > le_pairs && be_pairs as f64 / total_pairs as f64 >= THRESHOLD {
        return Some(false);
    }
    None
}

/// Decode the HTML named and numeric entities handled by the lightweight HTML parser.
pub(crate) fn decode_entities(input: &str) -> String {
    if !input.contains('&') {
        return input.to_owned();
    }
    let mut out = String::with_capacity(input.len());
    let mut rest = input;
    while let Some(amp) = rest.find('&') {
        out.push_str(&rest[..amp]);
        let after = &rest[amp..];
        if let Some(semi) = after.find(';') {
            let entity = &after[1..semi];
            if let Some(decoded) = decode_entity(entity) {
                out.push_str(&decoded);
                rest = &after[semi + 1..];
                continue;
            }
        }
        out.push('&');
        rest = &after[1..];
    }
    out.push_str(rest);
    out
}

fn decode_entity(entity: &str) -> Option<String> {
    if let Some(hex) = entity
        .strip_prefix("#x")
        .or_else(|| entity.strip_prefix("#X"))
    {
        return u32::from_str_radix(hex, 16)
            .ok()
            .and_then(char::from_u32)
            .map(|c| c.to_string());
    }
    if let Some(dec) = entity.strip_prefix('#') {
        return dec
            .parse::<u32>()
            .ok()
            .and_then(char::from_u32)
            .map(|c| c.to_string());
    }
    let value = match entity {
        "amp" => "&",
        "lt" => "<",
        "gt" => ">",
        "quot" => "\"",
        "apos" => "'",
        "nbsp" => " ",
        _ => return None,
    };
    Some(value.to_owned())
}

/// Count `\n` bytes in a UTF-8 string slice.
pub(crate) fn count_newlines(text: &str) -> usize {
    text.bytes().filter(|&b| b == b'\n').count()
}

/// Count Unicode scalar values.
pub(crate) fn char_len(text: &str) -> usize {
    text.chars().count()
}
