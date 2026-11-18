fn main() {
    let value = Box::new(7);
    drop(value);
}
