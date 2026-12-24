#import <Foundation/Foundation.h>
#import "Foo.h"
#include <stddef.h>

#define MAX_LABEL_LENGTH 32
#define CLAMP_LENGTH(n) ((n) < MAX_LABEL_LENGTH ? (n) : MAX_LABEL_LENGTH)

#if defined(DEBUG)
#define LOG_PREFIX @"debug: "
#else
#define LOG_PREFIX @"info: "
#endif

static NSString *LabelPrefix(void) {
    return @"visit " @"log: ";
}

void LogLabel(NSString *label) {
    const char *format = "label" "-length";
    size_t length = CLAMP_LENGTH([label length]);
    NSString *prefix = [LOG_PREFIX stringByAppendingString:LabelPrefix()];
    NSLog(@"%@%s=%zu", prefix, format, length);
}
