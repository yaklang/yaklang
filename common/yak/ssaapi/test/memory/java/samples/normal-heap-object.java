class Node {
    int value;
    Node next;
}

public class Main {
    public static void main(String[] args) {
        Node head = new Node();
        head.value = 7;
        head.next = new Node();
        head.next.value = 8;
        int sum = head.value + head.next.value;
    }
}