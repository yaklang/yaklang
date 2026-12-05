struct Pair {
    int x;
    int y;
};

int main() {
    struct Pair pair;
    pair.x = 1;
    return pair.x + pair.y;
}
