#import <Foundation/Foundation.h>

typedef void (^StepBlock)(NSInteger);

namespace demo {

class Counter {
 public:
  explicit Counter(int start) : value_(start) {}
  int Next() { return ++value_; }

 private:
  int value_;
};

template <typename T>
T Twice(T input) {
  return input + input;
}

}  // namespace demo

@interface CppWorker : NSObject
- (NSInteger)work:(NSInteger)input;
@end

@implementation CppWorker

- (NSInteger)run:(NSInteger)input {
  demo::Counter counter((int)input);
  auto lambda = [](int a, int b) -> int { return a + b; };
  auto raw = R"raw({"ok": true})raw";
  auto *heap = new int(7);
  delete heap;
  decltype(input) copy = input;
  StepBlock step = ^(NSInteger value) {
      copy += value;
  };
  step(lambda(input, counter.Next()));
  std::string text = raw;
  NSInteger result = copy + (NSInteger)text.size();
  return result;
}

- (NSInteger)work:(NSInteger)input {
  NSInteger value = [self run:input];
  return demo::Twice(value);
}

@end
