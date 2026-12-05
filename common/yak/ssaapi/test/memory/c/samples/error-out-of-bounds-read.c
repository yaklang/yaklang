int out_of_bounds_read(void) {
    int values[3] = {1, 2, 3};
    return values[4];
}
