#include <stdlib.h>
#include <string.h>

struct packet {
    int len;
    char data[16];
};

int main() {
    struct packet *p = (struct packet *)malloc(sizeof(struct packet));
    p->len = 4;
    p->len = p->len + 1;
    memset(p->data, 0, sizeof(p->data));
    memcpy(p->data, "ok", 2);
    free(p);
    return 0;
}
