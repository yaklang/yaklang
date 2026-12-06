#include <stdlib.h>

struct Point {
    int x;
    int y;
};

int main() {
    struct Point *p = (struct Point *)malloc(sizeof(struct Point));
    p->x = 1;
    p->y = 2;
    int sum = p->x + p->y;
    free(p);
    return sum;
}
