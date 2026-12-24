#import <Foundation/Foundation.h>

@interface EmptyRecord : NSObject
@end

@implementation EmptyRecord
@end

#define JOIN_BYTES(high, low) \
    (((high) << 8) | (low))

/* A function pointer selects the operation applied to each byte. */
static unsigned int MixByte(unsigned int state, unsigned int byte) {
    return ((state << 3) | (state >> 5)) ^ byte;
}

unsigned int FoldBytes(const unsigned char *bytes, int length) {
    unsigned int (*step)(unsigned int state, unsigned int byte) = MixByte;
    const unsigned char *bounds[2] = {bytes, bytes + length};
    const unsigned char *cursor = bounds[0];
    unsigned int state = JOIN_BYTES(0x12, 0x34);

    // Stop at the one-past-the-end pointer.
    while (cursor < bounds[1]) {
        state = (*step)(state, *cursor);
        cursor++;
    }
    return state & 0xffff;
}
