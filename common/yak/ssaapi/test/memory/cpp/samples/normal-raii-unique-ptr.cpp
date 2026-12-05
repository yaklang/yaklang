#include <memory>

struct Guard {
    int value;
    ~Guard() { value = 0; }
};

int main() {
    std::unique_ptr<Guard> guard(new Guard());
    guard->value = 3;
    int result = guard->value;
    return result;
}