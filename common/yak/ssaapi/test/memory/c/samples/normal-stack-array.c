int main() {
    int values[4];
    values[0] = 1;
    values[3] = 4;
    for (int i = 0; i < 4; i++) {
        values[i] = i;
    }
    int sum = values[0] + values[2] + values[3];
    return sum;
}