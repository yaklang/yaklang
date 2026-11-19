void out_of_bounds_write(void) {
    int values[3] = {0, 0, 0};
    values[4] = 9;
}
