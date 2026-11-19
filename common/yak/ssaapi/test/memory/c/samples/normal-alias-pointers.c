#include <stdlib.h>

int main() {
    int *p = (int *)malloc(sizeof(int));
    int *q = p;
    *p = 11;
    int value = *q;
    *p = value + 1;
    free(p);
    return 0;
}
