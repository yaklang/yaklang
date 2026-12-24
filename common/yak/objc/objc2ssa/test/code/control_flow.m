int ScoreReadings(const int *readings, int count, int limit) {
    int score = 0;
    for (int i = 0; i < count; i++) {
        int value = readings[i];
        if (value < 0) {
            continue;
        } else if (value > limit) {
            break;
        } else {
            score += value;
        }
    }

    while (score > 100) {
        score /= 2;
    }
    do {
        score++;
    } while (score < 10);

    switch (score % 3) {
        case 0:
            score += 2;
            break;
        case 1:
            score--;
            break;
        default:
            return score;
    }
    return score > limit ? limit : score;
}
