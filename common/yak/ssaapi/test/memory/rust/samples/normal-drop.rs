struct Guard {
    value: i32,
}

fn main() {
    let guard = Guard { value: 1 };
    let value = guard.value;
    drop(guard);
    println!("{}", value);
}