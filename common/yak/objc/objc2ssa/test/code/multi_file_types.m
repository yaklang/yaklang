#import <Foundation/Foundation.h>
#import <CoreGraphics/CoreGraphics.h>

@class Catalog;

@interface CatalogReader : NSObject
@property (nonatomic, strong) Catalog *catalog;
@property (nonatomic, assign) CGFloat scale;
- (BOOL)readRows:(NSArray *)rows atIndex:(NSInteger)index error:(NSError **)error;
@end

@implementation CatalogReader
- (BOOL)readRows:(NSArray *)rows atIndex:(NSInteger)index error:(NSError **)error {
    @try {
        NSDictionary *row = [rows objectAtIndex:index];
        NSString *key = @"scale";
        id value = [row objectForKey:key];
        self.scale = [value doubleValue];
        return YES;
    } @catch (NSException *exception) {
        if (error != NULL) {
            NSDictionary *info = @{NSLocalizedDescriptionKey: [exception reason]};
            *error = [NSError errorWithDomain:@"Catalog" code:1 userInfo:info];
        }
        return NO;
    }
}
@end
