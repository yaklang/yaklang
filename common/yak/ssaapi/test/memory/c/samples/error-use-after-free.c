#include <stdlib.h>

struct Node { int value; };

int main(void) {
    struct Node *p = (struct Node *)malloc(sizeof(struct Node));
    if (!p) return 1;
    p->value = 7;
    free(p);
    p->value = 8; /* write after release */
    return 0;
}
