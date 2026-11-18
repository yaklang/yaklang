#include <stdlib.h>

int *bad_return(void) {
    int *p = (int *)malloc(sizeof(int));
    if (!p) return NULL;
    free(p);
    return p; /* returned pointer no longer owns live storage */
}
