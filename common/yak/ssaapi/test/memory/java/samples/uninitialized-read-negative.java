package p;

class UninitializedReadNegative {
    int read() {
        int value;
        value = 3;
        return value;
    }
}
