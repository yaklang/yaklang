#import <Foundation/Foundation.h>

NSDictionary *SampleLiterals(void) {
    int count = 3;
    float weight = 1.25f;
    char marker = '#';
    NSString *label = @"sample";
    NSNumber *enabled = @YES;
    NSNumber *disabled = @NO;
    NSNumber *first = @1;
    SEL append = @selector(stringByAppendingString:);
    const char *encoding = @encode(int);

    NSArray *values = @[first, @(count), @(weight), @(marker)];
    NSDictionary *record = @{
        @"label": label,
        @"flags": @[enabled, disabled],
        @"values": values,
        @"selector": NSStringFromSelector(append),
        @"encoding": [NSString stringWithUTF8String:encoding]
    };
    return record;
}
