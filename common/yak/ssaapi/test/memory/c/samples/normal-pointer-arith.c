#include <stdlib.h>

int main() {
    int *array = (int *)malloc(4 * sizeof(int));
    array[0] = 1;
    array[1] = 2;
    array[2] = 3;
    array[3] = 4;
    int *second = array + 1;
    int sum = second[0] + *(array + 3);
    array[0] = sum;
    free(array);
    return 0;
}
