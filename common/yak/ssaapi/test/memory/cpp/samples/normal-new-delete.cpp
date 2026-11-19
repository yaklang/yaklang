struct Widget {
    int id;
    Widget *next;
};

int main() {
    Widget *widget = new Widget();
    widget->id = 7;
    widget->next = new Widget();
    widget->next->id = 8;
    int result = widget->id + widget->next->id;
    delete widget->next;
    delete widget;
    return result;
}