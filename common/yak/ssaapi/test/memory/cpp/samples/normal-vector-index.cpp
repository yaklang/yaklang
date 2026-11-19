#include <vector>

int main() {
    std::vector<int> values(4);
    values[0] = 1;
    values[3] = 4;
    int result = values[0] + values[values.size() - 1];
    return result;
}