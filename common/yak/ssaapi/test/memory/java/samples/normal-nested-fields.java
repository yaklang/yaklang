class Inner {
    int a;
    int b;
}

class Outer {
    Inner inner;
    String tag;
}

public class Main {
    public static void main(String[] args) {
        Outer outer = new Outer();
        outer.inner = new Inner();
        outer.inner.a = 1;
        outer.inner.b = 2;
        outer.tag = "x";
        int sum = outer.inner.a + outer.inner.b;
    }
}