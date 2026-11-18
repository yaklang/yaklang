fn main() {
    let value = Box::new(7);
    drop(value);
    println!("{}", value); // use after drop
}
