import java.io.ByteArrayInputStream;
import java.io.IOException;

public class Main {
    public static void main(String[] args) {
        try (ByteArrayInputStream input = new ByteArrayInputStream(new byte[] {1, 2, 3})) {
            int value = input.read();
        } catch (IOException error) {
            return;
        }
    }
}