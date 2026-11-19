package p;

class OutOfBoundsReadPositive {
    int read() {
        int[] values = new int[3];
        return values[4];
    }
}
