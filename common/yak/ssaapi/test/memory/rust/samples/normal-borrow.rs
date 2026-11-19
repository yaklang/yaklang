struct Counter {
    value: i32,
}

fn read(counter: &Counter) -> i32 {
    counter.value
}

fn bump(counter: &mut Counter) {
    counter.value += 1;
}

fn main() {
    let mut counter = Counter { value: 1 };
    bump(&mut counter);
    let value = read(&counter);
    println!("{}", value);
}