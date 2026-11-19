public class Main {
    public static void main(String[] args) {
        int[] values = new int[4];
        values[0] = 1;
        values[3] = 4;
        int[][] matrix = new int[2][2];
        matrix[0][1] = 2;
        matrix[1][0] = 3;
        int sum = values[0] + values[3] + matrix[0][1] + matrix[1][0];
    }
}