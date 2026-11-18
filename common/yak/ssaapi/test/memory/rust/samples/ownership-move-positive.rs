fn main() {
    let original = String::from("memory");
    let moved = original;
    println!("{original}"); // use after move
    drop(moved);
}
