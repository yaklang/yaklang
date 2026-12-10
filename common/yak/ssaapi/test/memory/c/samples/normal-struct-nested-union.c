struct point {
    int x;
    int y;
};

struct shape {
    struct point origin;
    struct point size;
    union {
        int tag;
        unsigned int raw;
    } id;
};

int main() {
    struct shape s;
    s.origin.x = 1;
    s.origin.y = 2;
    s.size.x = 10;
    s.size.y = 20;
    s.id.tag = 7;
    return s.origin.x + s.size.y + s.id.tag;
}