package p;

import java.io.FileInputStream;

class ResourceLeakPositive {
    void read() throws Exception {
        FileInputStream stream = new FileInputStream("data.bin");
        stream.read();
    }
}
