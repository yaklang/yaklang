#import <Foundation/Foundation.h>

NSString *FirstTitle(NSArray *titles, NSObject *lock) {
    @autoreleasepool {
        NSString *result = nil;
        @try {
            @synchronized (lock) {
                if ([titles count] == 0) {
                    @throw [NSException exceptionWithName:@"EmptyList"
                                                   reason:@"No titles"
                                                 userInfo:nil];
                }
                result = [titles objectAtIndex:0];
            }
        } @catch (NSException *exception) {
            result = [exception reason];
        } @finally {
            NSLog(@"Title: %@", result);
        }
        return result;
    }
}
