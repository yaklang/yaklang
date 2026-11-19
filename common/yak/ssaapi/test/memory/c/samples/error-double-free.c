#include <stdlib.h>

int main(void) {
    int *p = (int *)malloc(sizeof(int));
    if (!p) return 1;
    free(p);
    free(p); /* second release */
    return 0;
}
