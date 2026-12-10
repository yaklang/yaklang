package p;

import java.io.FileInputStream;

class ResourceLeakNegative {
    void read() throws Exception {
        try (FileInputStream stream = new FileInputStream("data.bin")) {
            stream.read();
        }
    }
}
