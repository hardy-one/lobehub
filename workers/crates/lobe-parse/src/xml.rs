/// Return the local part of an XML qualified name (`w:pStyle` -> `pStyle`).
pub(crate) fn local_name(name: &[u8]) -> &[u8] {
    name.rsplit(|&b| b == b':').next().unwrap_or(name)
}
