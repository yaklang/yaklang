#include <string.h>

int main() {
    char buffer[16];
    char copy[6];
    memset(buffer, 0, sizeof(buffer));
    strcpy(buffer, "hello");
    memcpy(copy, buffer, sizeof(copy));
    return copy[0];
}