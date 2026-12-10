struct Payload {
    value: i32,
}

fn consume(payload: Payload) -> i32 {
    payload.value
}

fn main() {
    let payload = Payload { value: 7 };
    let result = consume(payload);
    println!("{}", result);
}