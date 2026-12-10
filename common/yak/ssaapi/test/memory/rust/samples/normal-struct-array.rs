struct Item {
    id: i32,
    weight: i32,
}

fn main() {
    let items = [
        Item { id: 1, weight: 2 },
        Item { id: 3, weight: 4 },
    ];
    let first = items[0].id;
    let last = items[items.len() - 1].weight;
    let slice = &items[0..2];
    println!("{} {}", first, last + slice[1].id);
}