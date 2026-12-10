fn consume(value: String) {
    let _ = value;
}

fn main() {
    let original = String::from("memory");
    let moved = original;
    consume(moved);
    consume(original); // use after move
}
