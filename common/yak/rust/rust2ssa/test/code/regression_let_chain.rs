fn label(union: &&u8, value: Option<u8>) -> Option<u8> {
    let separator = "\\";
    let continued = b"one\
        two";
    if !separator.is_empty() && let Some(x) = value {
        return Some(x + **union + continued[0]);
    }
    None
}
