#import <Foundation/Foundation.h>

@protocol Forward;

@protocol Named <NSObject>
@required
- (NSString *)displayName;
@optional
- (void)rename:(NSString *)name;
@end

@interface Foo : NSObject <Named>
@property (nonatomic, weak) id<Forward> delegate;
@end

@interface Foo ()
@property (nonatomic, copy) NSString *name;
@end

@implementation Foo
- (NSString *)displayName {
    return self.name;
}

- (void)rename:(NSString *)name {
    self.name = name;
}
@end

@interface Foo (Cat)
- (NSString *)uppercaseName;
@end

@implementation Foo (Cat)
- (NSString *)uppercaseName {
    return [[self displayName] uppercaseString];
}
@end
