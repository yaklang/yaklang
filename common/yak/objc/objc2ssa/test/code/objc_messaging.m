#import <Foundation/Foundation.h>

@interface MessageComposer : NSObject
- (NSString *)bar:(int)number;
- (NSString *)foo:(NSString *)text baz:(int)count;
@end

@implementation MessageComposer
- (NSString *)bar:(int)number {
    return [NSString stringWithFormat:@"item %d", number];
}

- (NSString *)foo:(NSString *)text baz:(int)count {
    return [NSString stringWithFormat:@"%@ x %d", text, count];
}
@end

NSString *ComposeLabel(MessageComposer *a, MessageComposer *b) {
    NSString *line = [a foo:[b bar:1] baz:2];
    NSString *title = [[line uppercaseString] stringByAppendingString:@"!"];
    return [title stringByReplacingOccurrencesOfString:@" " withString:@"-"];
}
