package test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

// Check the inherited member before mutation as well as the two distinct
// reaching values after the copy is modified.
func TestNestedValueCopyKeepsSourceMembers(t *testing.T) {
	ssatest.CheckPrintlnValue(`
struct Cell { int n; };
struct Row { struct Cell cells[2]; };
int main(void) {
    struct Row a;
    a.cells[1].n = 7;
    struct Row b = a;
    println(b.cells[1].n);
    b.cells[1].n = 9;
    println(a.cells[1].n);
    println(b.cells[1].n);
    return 0;
}`, []string{"7", "7", "9"}, t)
}
