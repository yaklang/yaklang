#import <Foundation/Foundation.h>

typedef NS_ENUM(NSInteger, LabelStyle) {
    LabelStylePlain,
    LabelStyleQuoted
};

typedef NS_OPTIONS(NSUInteger, LabelOptions) {
    LabelOptionNone = 0,
    LabelOptionUppercase = 1 << 0,
    LabelOptionExclamation = 1 << 1
};

// This function uses manual reference counting, not ARC.
NSString *FormatLabel(NSString *input, LabelStyle style, LabelOptions options) {
    NSString *held = [input retain];
    NSMutableString *text = [[NSMutableString alloc] initWithString:held];
    [held release];

    if (options & LabelOptionUppercase) {
        [text setString:[text uppercaseString]];
    }
    if (options & LabelOptionExclamation) {
        [text appendString:@"!"];
    }
    if (style == LabelStyleQuoted) {
        [text insertString:@"\"" atIndex:0];
        [text appendString:@"\""];
    }
    return [text autorelease];
}
