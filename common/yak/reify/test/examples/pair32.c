struct pair { int a; int b; };

static int sum(struct pair *p) { return p->a + p->b; }

int main(void) {
    struct pair p = {3, 4};
    return sum(&p) == 7 ? 0 : 1;
}
