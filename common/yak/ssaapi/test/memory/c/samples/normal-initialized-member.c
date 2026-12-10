struct Pair {
    int x;
    int y;
};

int main() {
    struct Pair pair;
    pair.x = 1;
    pair.y = 2;
    return pair.x + pair.y;
}
