class Holder {
    int value;
}

public class Main {
    static Holder pick(boolean flag) {
        Holder left = new Holder();
        Holder right = new Holder();
        Holder chosen;
        if (flag) {
            chosen = left;
        } else {
            chosen = right;
        }
        chosen.value = 1;
        return chosen;
    }

    public static void main(String[] args) {
        pick(true);
    }
}