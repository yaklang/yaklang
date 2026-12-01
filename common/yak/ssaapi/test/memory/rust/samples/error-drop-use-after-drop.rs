fn consume(value: Box<i32>) {
    let _ = value;
}

fn main() {
    let value = Box::new(7);
    drop(value);
    consume(value); // use after drop
}
