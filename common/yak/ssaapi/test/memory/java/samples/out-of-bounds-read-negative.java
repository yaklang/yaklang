package p;

class OutOfBoundsReadNegative {
    int read() {
        int[] values = new int[3];
        return values[2];
    }
}
