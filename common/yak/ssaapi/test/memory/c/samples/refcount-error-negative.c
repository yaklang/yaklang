typedef struct RefObject {
    int ref_count;
} RefObject;

void retain_ref(RefObject *value) {
    value->ref_count++;
}

void release_ref(RefObject *value) {
    value->ref_count--;
}

void balanced_release(void) {
    RefObject value = {1};
    retain_ref(&value);
    release_ref(&value);
    release_ref(&value);
}
