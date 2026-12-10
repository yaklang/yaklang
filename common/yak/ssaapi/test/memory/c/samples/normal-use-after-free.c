#include <stdlib.h>

struct Node { int value; };

int main(void) {
    struct Node *p = (struct Node *)malloc(sizeof(struct Node));
    p->value = 7;
    free(p);
    return 0;
}
