#include <stdlib.h>

int *transfer_ownership(void) {
    int *p = (int *)malloc(sizeof(int));
    if (!p) return NULL;
    return p; /* ownership escapes to the caller */
}
