#include <stdlib.h>

int main(void) {
    int *p = (int *)malloc(sizeof(int));
    *p = 7;
    free(p);
    return 0;
}
