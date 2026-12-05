#include <string.h>

struct bundle { char **names; };

static int first(struct bundle *b) { return (int)strlen(b->names[0]); }

int main(void) {
    char *names[2] = {"ab", "cd"};
    struct bundle b = {names};
    return first(&b);
}
