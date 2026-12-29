//go:build !irify_exclude

package objc_test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestObjCInterproceduralFlow(t *testing.T) {
	const program = `
int origin(void) { return 13; }
void observe(int value) {}
int leaf(int x) { return x + 1; }
@interface Picker : NSObject
@property(nonatomic) int item;
@property(nonatomic) int other;
- (int)relay:(int)x;
- (int)read;
@end
@implementation Picker
- (int)relay:(int)x { return leaf(x); }
- (int)read { return self.item; }
@end
int choose(int n, int x, int y) {
    int result = 0;
    if (n > 0) { result = x; } else { result = y; }
    return result;
}
int accumulate(int n, int x) {
    int total = 0;
    for (int i = 0; i < n; i++) { total = total + leaf(x); }
    return total;
}
int route(int k, int x, int y) {
    int result = 0;
    switch (k) {
    case 1: result = 3; break;
    case 2: result = x; break;
    default: result = y;
    }
    return result;
}
void run(Picker *picker) {
    int input = origin();
    int left = [picker relay:input];
    int right = [picker relay:7];
`
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"nested message return", "observe(left);", true},
		{"sibling message", "observe(right);", false},
		{"if true", "observe(choose(1, input, 7));", true},
		{"if false", "observe(choose(0, input, 7));", false},
		{"else return", "observe(choose(0, 7, input));", true},
		{"loop back edge", "observe(accumulate(3, input));", true},
		{"zero iterations", "observe(accumulate(0, input));", false},
		{"switch first", "observe(route(1, input, 7));", false},
		{"switch second", "observe(route(2, input, 7));", true},
		{"switch default", "observe(route(9, 7, input));", true},
		{"unselected default", "observe(route(2, 7, input));", false},
		{"receiver field", "picker.item = input; picker.other = 7; observe([picker read]);", true},
		{"unrelated field", "picker.item = 7; picker.other = input; observe([picker read]);", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.CheckQueries(t, ssaconfig.OBJC, "main.m", program+tc.body+"\n}\n", tc.want, flow.Backward, flow.Forward)
		})
	}
}
