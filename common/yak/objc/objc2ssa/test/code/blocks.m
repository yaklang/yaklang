typedef int (^ValueTransform)(int value);

static ValueTransform AddOffset(int offset) {
    return ^int(int value) {
        return value + offset;
    };
}

static void VisitValues(int count, void (^visitor)(int value)) {
    for (int i = 0; i < count; i++) {
        visitor(i);
    }
}

int SumShiftedValues(int count) {
    __block int total = 0;
    ValueTransform shift = AddOffset(2);
    void (^b)(int) = ^(int value) {
        total += shift(value);
    };
    VisitValues(count, b);
    VisitValues(2, ^(int value) {
        total += value;
    });
    return total;
}
