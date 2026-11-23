#include <stdlib.h>

int main() {
    int *p = (int *)malloc(sizeof(int));
    int *q = p;
    free(p);
    *q = 7;
    return 0;
}