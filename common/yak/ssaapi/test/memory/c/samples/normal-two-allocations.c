#include <stdlib.h>

int main() {
    int *p = (int *)malloc(sizeof(int));
    int *q = (int *)malloc(sizeof(int));
    *p = 1;
    *q = 2;
    free(p);
    free(q);
    return 0;
}