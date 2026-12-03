int alloc_size(void) {
    return 4;
}

int main() {
    char *p = (char*)malloc(alloc_size());
    p[4] = 1;
    return 0;
}
