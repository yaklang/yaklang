//go:build !irify_exclude

package objc_test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestObjCMessageFlow(t *testing.T) {
	const header = `
@interface Picker : NSObject
- (int)pick:(int)first second:(int)second;
- (int)pick:(int)first ignoring:(int)second;
@end
`
	const implementation = `#import "Picker.h"
@implementation Picker
- (int)pick:(int)first second:(int)second { return second; }
- (int)pick:(int)first ignoring:(int)second { return first; }
@end
`
	const caller = `#import "Picker.h"
int origin(void) { return 13; }
void observe(int value) {}
void run(Picker *picker) {
    int input = origin();
`
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"second selector argument", `observe([picker pick:7 second:input]);`, true},
		{"ignored second argument", `observe([picker pick:7 ignoring:input]);`, false},
		{"first selector argument", `observe([picker pick:input ignoring:7]);`, true},
		{"ignored first argument", `observe([picker pick:input second:7]);`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow.CheckFiles(t, ssaconfig.OBJC, map[string]string{
				"Picker.h": header,
				"Picker.m": implementation,
				"main.m":   caller + tc.body + "\n}\n",
			}, tc.want, flow.Backward, flow.Forward)
		})
	}
}
