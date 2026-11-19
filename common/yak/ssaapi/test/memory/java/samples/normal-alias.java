class Box {
    int value;
}

public class Main {
    public static void main(String[] args) {
        Box first = new Box();
        Box second = first;
        first.value = 5;
        int value = second.value;
    }
}