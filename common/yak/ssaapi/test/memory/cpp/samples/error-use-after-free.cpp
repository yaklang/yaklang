struct Node {
    int value;
};

int consume(Node *node);

int main() {
    Node *node = new Node();
    node->value = 1;
    delete node;
    return consume(node);
}
