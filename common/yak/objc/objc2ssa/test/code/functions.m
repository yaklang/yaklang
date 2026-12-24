typedef struct Reading {
    int value;
    int adjustment;
} Reading;

typedef enum Direction {
    DirectionUp,
    DirectionDown
} Direction;

typedef int (*AdjustValue)(int value, int amount);

static int Increase(int value, int amount) {
    return value + amount;
}

static int Decrease(int value, int amount) {
    return value - amount;
}

int ApplyAdjustment(Reading *reading, Direction direction) {
    AdjustValue adjust = direction == DirectionUp ? Increase : Decrease;
    reading->value = adjust(reading->value, reading->adjustment);
    return reading->value;
}
