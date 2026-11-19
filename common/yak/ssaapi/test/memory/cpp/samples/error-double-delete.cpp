int main() {
    int *value = new int(1);
    delete value;
    delete value;
    return 0;
}