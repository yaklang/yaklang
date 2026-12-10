struct Node {
    int value;
};

int main() {
    Node *node = new Node();
    node->value = 1;
    return node->value;
}