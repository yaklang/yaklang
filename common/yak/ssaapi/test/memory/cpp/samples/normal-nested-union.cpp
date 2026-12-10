struct Point {
    int x;
    int y;
};

struct Shape {
    Point origin;
    Point size;
    union {
        int tag;
        unsigned int raw;
    } id;
};

int main() {
    Shape shape;
    shape.origin.x = 1;
    shape.origin.y = 2;
    shape.size.x = 10;
    shape.size.y = 20;
    shape.id.tag = 7;
    return shape.origin.x + shape.size.y + shape.id.tag;
}