#import <Foundation/Foundation.h>

@interface VisitLog : NSObject {
@private
    NSString *_title;
    NSInteger _visits;
}
@property (nonatomic, copy) NSString *title;
@property (nonatomic, readonly) NSString *identifier;
+ (VisitLog *)logWithTitle:(NSString *)title;
- (id)initWithTitle:(NSString *)title;
- (NSInteger)recordVisit;
@end

@implementation VisitLog
@synthesize title = _title;
@dynamic identifier;

+ (VisitLog *)logWithTitle:(NSString *)title {
    return [[self alloc] initWithTitle:title];
}

- (id)initWithTitle:(NSString *)title {
    self = [super init];
    if (self) {
        self.title = title;
        _visits = 0;
    }
    return self;
}

- (NSInteger)recordVisit {
    _visits++;
    NSLog(@"Visited %@", self.title);
    return _visits;
}
@end
