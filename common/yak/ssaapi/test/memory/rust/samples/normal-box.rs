struct Node {
    value: i32,
    next: Option<Box<Node>>,
}

fn main() {
    let tail = Box::new(Node { value: 2, next: None });
    let head = Box::new(Node { value: 1, next: Some(tail) });
    let sum = head.value + head.next.as_ref().unwrap().value;
    println!("{}", sum);
}