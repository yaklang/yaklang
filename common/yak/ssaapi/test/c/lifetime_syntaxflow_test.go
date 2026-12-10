package ssaapi

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/lifetime"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/ssatest"
)

// Lifetime native-call tests: uaf, doubleFree, oob, memLeak, nullCheck,
// uninitializedRead, heapAlloc, freeCall, derefSite, pointsTo and aliases.
// The shared case runner and expectations live in this file.

// ---- from uaf_syntaxflow_test.go ----
// UAF / doubleFree native category.
const uafNativeRule = `
$focus<uaf()> as $uaf
$focus<doubleFree()> as $df
alert $uaf for { level: "high", risk: "use-after-free" }
alert $df for { level: "high", risk: "double-free" }
`

const uafScanRule = `*<uaf()> as $uaf`

func uafScanCase(name, code string, wantUAF bool, contain ...string) ptrNativeConfigCase {
	want := map[string]ptrNativeWant{"uaf": {Min: 0, Max: 0}}
	if wantUAF {
		want["uaf"] = ptrNativeWant{Min: 1}
	}
	c := map[string][]string{}
	if len(contain) > 0 {
		c["uaf"] = contain
	}
	return ptrNativeConfigCase{Name: name, Code: code, Rule: uafScanRule, Want: want, Contain: c}
}

func TestC_UAF_Config(t *testing.T) {
	runPtrNativeConfigCases(t, append([]ptrNativeConfigCase{
		{
			Name: "struct member UAF after free",
			Code: `
#include <stdlib.h>
struct Node { int x; int y; };
int main() {
    struct Node *p = (struct Node*)malloc(sizeof(struct Node));
    p->x = 1;
    free(p);
    p->y = 2;
    return 0;
}
`,
			Rule:       `p as $focus` + uafNativeRule,
			Want:       map[string]ptrNativeWant{"uaf": {Min: 1}},
			WantAlerts: []string{"uaf"},
		},
		{
			Name: "struct nested int* field UAF",
			Code: `
#include <stdlib.h>
struct Wrapper { int *data; };
int main() {
    struct Wrapper *w = (struct Wrapper*)malloc(sizeof(struct Wrapper));
    w->data = (int*)malloc(sizeof(int));
    free(w->data);
    *w->data = 99;
    free(w);
    return 0;
}
`,
			Rule: uafScanRule,
			Want: map[string]ptrNativeWant{"uaf": {Min: 1}},
		},
		{
			Name: "multilevel int** UAF via slot",
			Code: `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    int **pp = &p;
    *p = 1;
    free(p);
    **pp = 2;
    return 0;
}
`,
			Rule:    `p as $focus` + uafNativeRule,
			Want:    map[string]ptrNativeWant{"uaf": {Min: 1}},
			Contain: map[string][]string{"uaf": {"2"}},
		},
		{
			Name: "struct linked alias UAF",
			Code: `
#include <stdlib.h>
struct Node { int v; struct Node *next; };
int main() {
    struct Node *p = (struct Node*)malloc(sizeof(struct Node));
    struct Node *q = p;
    p->v = 1;
    free(p);
    q->v = 2;
    return 0;
}
`,
			Rule: `
p as $focus
q as $alias
` + uafNativeRule + `
$alias<uaf()> as $uaf_alias
`,
			Want: map[string]ptrNativeWant{
				"uaf":       {Min: 1},
				"uaf_alias": {Min: 1},
			},
		},
		{
			Name: "target filter pa only",
			Code: `
#include <stdlib.h>
int main() {
    int *pa = (int*)malloc(sizeof(int));
    int *pb = (int*)malloc(sizeof(int));
    int *safe = (int*)malloc(sizeof(int));
    *safe = 0;
    free(pa);
    *pa = 11;
    free(pb);
    *pb = 22;
    return 0;
}
`,
			Rule: `
pa as $pa
pb as $pb
safe as $safe
<uaf(target=$pa)> as $uaf_pa
*<uaf(target=$pa)> as $uaf_pa_star
$pa<uaf()> as $uaf_pa_recv
<uaf(target=$pb)> as $uaf_pb
<uaf(target=$safe)> as $uaf_safe
`,
			Want: map[string]ptrNativeWant{
				"uaf_pa":      {Min: 1},
				"uaf_pa_star": {Min: 1},
				"uaf_pa_recv": {Min: 1},
				"uaf_pb":      {Min: 1},
				"uaf_safe":    {Min: 0, Max: 0},
			},
			Contain: map[string][]string{"uaf_pa": {"11"}},
			Absent:  map[string][]string{"uaf_pa": {"22"}},
		},
		{
			Name: "target alias q=p after free",
			Code: `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    int *q = p;
    free(p);
    *q = 3;
    return 0;
}
`,
			Rule: `
q as $focus
` + uafNativeRule,
			Want:    map[string]ptrNativeWant{"uaf": {Min: 1}},
			Contain: map[string][]string{"uaf": {"3"}},
		},
		{
			Name: "alert config",
			Code: `
#include <stdlib.h>
int main() {
    int *ptr = (int*)malloc(sizeof(int));
    free(ptr);
    *ptr = 20;
    return 0;
}
`,
			Rule: uafScanRule + `
alert $uaf for { level: "high", risk: "Use After Free" }
`,
			Want:       map[string]ptrNativeWant{"uaf": {Min: 1}},
			WantAlerts: []string{"uaf"},
		},
		{
			Name: "free? filter outputs the free call not the use site",
			Code: `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    *p = 10;
    free(p);
    *p = 20;
    return 0;
}
`,
			Rule:    `free?(* #-> <uaf()>) as $uaf`,
			Want:    map[string]ptrNativeWant{"uaf": {Min: 1}},
			Contain: map[string][]string{"uaf": {"free"}},
			Absent:  map[string][]string{"uaf": {"20"}},
		},
		{
			Name: "free? filter keeps only the free whose pointer has UAF",
			Code: `
#include <stdlib.h>
int main() {
    int *pa = (int*)malloc(sizeof(int));
    int *pb = (int*)malloc(sizeof(int));
    *pb = 0;
    free(pa);
    *pa = 11;
    free(pb);
    return 0;
}
`,
			Rule:    `free?(* #-> <uaf()>) as $uaf`,
			Want:    map[string]ptrNativeWant{"uaf": {Min: 1, Max: 1}},
			Contain: map[string][]string{"uaf": {"free"}},
			Absent:  map[string][]string{"uaf": {"11"}},
		},
		{
			Name: "free? filter empty when no UAF",
			Code: `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    *p = 10;
    free(p);
    return 0;
}
`,
			Rule: `free?(* #-> <uaf()>) as $uaf`,
			Want: map[string]ptrNativeWant{"uaf": {Min: 0, Max: 0}},
		},
	}, uafCoreCases()...))
}

func uafCoreCases() []ptrNativeConfigCase {
	return []ptrNativeConfigCase{
		uafScanCase("basic free then deref write", `
#include <stdlib.h>
int main() {
    int *ptr = (int*)malloc(sizeof(int));
    *ptr = 10;
    free(ptr);
    *ptr = 20;
    return 0;
}
`, true, "20"),
		uafScanCase("arrow member after free", `
#include <stdlib.h>
struct Node { int x; };
int main() {
    struct Node *p = (struct Node*)malloc(sizeof(struct Node));
    free(p);
    p->x = 1;
    return 0;
}
`, true, "1"),
		uafScanCase("copy alias q=p", `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    int *q = p;
    free(p);
    *q = 3;
    return 0;
}
`, true, "3"),
		uafScanCase("if may-free then use after join", `
#include <stdlib.h>
int main(int abrt) {
    int *ptr = (int*)malloc(sizeof(int));
    *ptr = 10;
    if (abrt) { free(ptr); }
    *ptr = 20;
    return 0;
}
`, true, "20"),
		uafScanCase("if-else free in then use after join", `
#include <stdlib.h>
int main(int cond) {
    int *p = (int*)malloc(sizeof(int));
    if (cond) { free(p); } else { *p = 1; }
    *p = 2;
    return 0;
}
`, true, "2"),
		uafScanCase("if free in both branches then use", `
#include <stdlib.h>
int main(int cond) {
    int *p = (int*)malloc(sizeof(int));
    if (cond) { free(p); } else { free(p); }
    *p = 9;
    return 0;
}
`, true, "9"),
		uafScanCase("if free in then use only in else is safe", `
#include <stdlib.h>
int main(int cond) {
    int *p = (int*)malloc(sizeof(int));
    if (cond) { free(p); } else { *p = 1; free(p); }
    return 0;
}
`, false),
		uafScanCase("for free then use after loop", `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    int i;
    for (i = 0; i < 1; i++) { free(p); }
    *p = 7;
    return 0;
}
`, true),
		uafScanCase("for alloc use free inside body is safe", `
#include <stdlib.h>
int main() {
    int i;
    for (i = 0; i < 3; i++) {
        int *p = (int*)malloc(sizeof(int));
        *p = 1;
        free(p);
    }
    return 0;
}
`, false),
		uafScanCase("while free then use after loop", `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    int i = 0;
    while (i < 1) { free(p); i++; }
    *p = 6;
    return 0;
}
`, true),
		uafScanCase("for free then use in later iteration", `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    int i;
    for (i = 0; i < 2; i++) {
        if (i == 0) { free(p); } else { *p = 5; }
    }
    return 0;
}
`, true),
		uafScanCase("if inside for free then use after for", `
#include <stdlib.h>
int main(int flag) {
    int *p = (int*)malloc(sizeof(int));
    int i;
    for (i = 0; i < 1; i++) { if (flag) { free(p); } }
    *p = 3;
    return 0;
}
`, true, "3"),
		uafScanCase("cross-func freep then use in caller", `
#include <stdlib.h>
void freep(int *p) { free(p); }
int main() {
    int *ptr = (int*)malloc(sizeof(int));
    freep(ptr);
    *ptr = 20;
    return 0;
}
`, true, "20"),
		uafScanCase("cross-func free then pass to user", `
#include <stdlib.h>
void touch(int *p) { *p = 4; }
int main() {
    int *ptr = (int*)malloc(sizeof(int));
    free(ptr);
    touch(ptr);
    return 0;
}
`, true),
		uafScanCase("cross-func wrapper free with alias", `
#include <stdlib.h>
void freep(int *p) { free(p); }
int main() {
    int *p = (int*)malloc(sizeof(int));
    int *q = p;
    freep(p);
    *q = 8;
    return 0;
}
`, true, "8"),
		uafScanCase("cross-func freep under if then use", `
#include <stdlib.h>
void freep(int *p) { free(p); }
int main(int cond) {
    int *p = (int*)malloc(sizeof(int));
    if (cond) { freep(p); }
    *p = 11;
    return 0;
}
`, true, "11"),
		uafScanCase("safe use before free", `
#include <stdlib.h>
int main() {
    int *ptr = (int*)malloc(sizeof(int));
    *ptr = 10;
    free(ptr);
    return 0;
}
`, false),
		uafScanCase("safe null after free", `
#include <stdlib.h>
int main() {
    int *ptr = (int*)malloc(sizeof(int));
    free(ptr);
    ptr = 0;
    return 0;
}
`, false),
		uafScanCase("unrelated pointer not uaf", `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    int *r = (int*)malloc(sizeof(int));
    free(p);
    *r = 1;
    free(r);
    return 0;
}
`, false),
		uafScanCase("cross-func safe freep without later use", `
#include <stdlib.h>
void freep(int *p) { free(p); }
int main() {
    int *ptr = (int*)malloc(sizeof(int));
    *ptr = 1;
    freep(ptr);
    return 0;
}
`, false),
		uafScanCase("param free then call use", `
#include <stdlib.h>
void sink(int *q);
void f(int *p) { free(p); sink(p); }
`, true),
		uafScanCase("param free then arrow member write", `
#include <stdlib.h>
struct Node { int x; };
void f(struct Node *p) { free(p); p->x = 1; }
`, true, "1"),
		uafScanCase("param may-free then call use after join", `
#include <stdlib.h>
void sink(int *q);
void f(int *p, int c) { if (c) { free(p); } sink(p); }
`, true),
		uafScanCase("param use then free is safe", `
#include <stdlib.h>
void sink(int *q);
void f(int *p) { sink(p); free(p); }
`, false),
		uafScanCase("param free without later use is safe", `
#include <stdlib.h>
void f(int *p) { free(p); }
`, false),
		uafScanCase("double free via int** wrapper", `
#include <stdlib.h>
void free2(int **a) { free(*a); }
int main() {
    int *p = (int*)malloc(20);
    free2(&p);
    free2(&p);
    return 0;
}
`, true),
		uafScanCase("double free basic", `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    free(p);
    free(p);
    return 0;
}
`, true),
		uafScanCase("double free via alias q=p", `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    int *q = p;
    free(p);
    free(q);
    return 0;
}
`, true),
		uafScanCase("double free freep then free", `
#include <stdlib.h>
void freep(int *p) { free(p); }
int main() {
    int *p = (int*)malloc(sizeof(int));
    freep(p);
    free(p);
    return 0;
}
`, true),
		uafScanCase("double free on formal parameter", `
#include <stdlib.h>
void f(int *p) { free(p); free(p); }
`, true),
		uafScanCase("may-free then free is double free", `
#include <stdlib.h>
int main(int abrt) {
    int *p = (int*)malloc(sizeof(int));
    if (abrt) { free(p); }
    free(p);
    return 0;
}
`, true),
		uafScanCase("free once is safe not double free", `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    *p = 1;
    free(p);
    return 0;
}
`, false),
	}
}

func TestC_UAF_LifetimeAPI(t *testing.T) {
	code := `
#include <stdlib.h>
int main() {
    int *ptr = (int*)malloc(sizeof(int));
    free(ptr);
    *ptr = 20;
    return 0;
}
`
	ssatest.CheckWithNameOnlyInMemory("", t, code, func(prog *ssaapi.Program) error {
		findings := lifetime.FindUAFUses(prog.Program)
		require.Greater(t, len(findings), 0)
		return nil
	}, ssaapi.WithLanguage(ssaconfig.C))
}

func TestC_UAF_LifetimeAPI_DoubleFree(t *testing.T) {
	code := `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    free(p);
    free(p);
    return 0;
}
`
	ssatest.CheckWithNameOnlyInMemory("", t, code, func(prog *ssaapi.Program) error {
		findings := lifetime.FindUAFUses(prog.Program)
		require.Greater(t, len(findings), 0)
		hasDF := false
		for _, f := range findings {
			if f.Kind == lifetime.KindDoubleFree {
				hasDF = true
				require.NotNil(t, f.Use)
				require.Greater(t, f.FreedObj, int64(0))
			}
		}
		require.True(t, hasDF, "expected KindDoubleFree finding, got %#v", findings)
		return nil
	}, ssaapi.WithLanguage(ssaconfig.C))
}

// TestC_UAF_Config_Ex — soft assertions for known analysis gaps.
func TestC_UAF_Config_Ex(t *testing.T) {
	cases := []ptrNativeConfigCase{
		uafScanCase("nested wrapper freep2 then use", `
#include <stdlib.h>
void freep(int *p) { free(p); }
void freep2(int *p) { freep(p); }
int main() {
    int *p = (int*)malloc(sizeof(int));
    freep2(p);
    *p = 7;
    return 0;
}
`, true, "7"),
		uafScanCase("nested wrapper freep2 then free is double free", `
#include <stdlib.h>
void freep(int *p) { free(p); }
void freep2(int *p) { freep(p); }
int main() {
    int *p = (int*)malloc(sizeof(int));
    freep2(p);
    free(p);
    return 0;
}
`, true),
		uafScanCase("null after free then deref is safe", `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    free(p);
    p = 0;
    *p = 1;
    return 0;
}
`, false),
		uafScanCase("global free then use", `
#include <stdlib.h>
int *g;
int main() {
    g = (int*)malloc(sizeof(int));
    free(g);
    *g = 3;
    return 0;
}
`, true, "3"),
		uafScanCase("param free then bare star write", `
#include <stdlib.h>
void f(int *p) { free(p); *p = 9; }
`, true, "9"),
		uafScanCase("struct field free then use", `
#include <stdlib.h>
struct Box { int *buf; };
int main() {
    struct Box b;
    b.buf = (int*)malloc(sizeof(int));
    free(b.buf);
    *b.buf = 5;
    return 0;
}
`, true, "5"),
		uafScanCase("use old pointer after realloc move", `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(8);
    int *q = (int*)realloc(p, 16);
    *p = 6;
    free(q);
    return 0;
}
`, true, "6"),
		uafScanCase("store freed ptr then load and use", `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    int **slot = (int**)malloc(sizeof(int*));
    free(p);
    *slot = p;
    *(*slot) = 8;
    free(slot);
    return 0;
}
`, true, "8"),
		uafScanCase("free then pass to store-only sink is safe target", `
#include <stdlib.h>
static int *held;
void hold(int *p) { held = p; }
int main() {
    int *p = (int*)malloc(sizeof(int));
    free(p);
    hold(p);
    return 0;
}
`, false),
		uafScanCase("triple wrapper freep3 then use", `
#include <stdlib.h>
void freep(int *p) { free(p); }
void freep2(int *p) { freep(p); }
void freep3(int *p) { freep2(p); }
int main() {
    int *p = (int*)malloc(sizeof(int));
    freep3(p);
    *p = 2;
    return 0;
}
`, true, "2"),
		uafScanCase("wrapper frees local alias of param", `
#include <stdlib.h>
void freep(int *p) {
    int *q = p;
    free(q);
}
int main() {
    int *p = (int*)malloc(sizeof(int));
    freep(p);
    *p = 11;
    return 0;
}
`, true, "11"),
	}
	for i := range cases {
		cases[i].Soft = true
	}
	runPtrNativeConfigCases(t, cases)
}

// ---- from lifetime_ext_syntaxflow_test.go ----
// Ext natives: memLeak, nullCheck, pointsTo, aliases.
const extNativeRule = `
$focus<memLeak()> as $leak
$focus<nullCheck()> as $chk
$focus<pointsTo()> as $pto
$alias<aliases(target=$focus)> as $alias_hit
alert $leak for { level: "low", risk: "memory-leak" }
`

const memLeakScanRule = `*<memLeak()> as $leak`
const nullCheckScanRule = `*<nullCheck()> as $chk`

func TestC_MemLeak_Config(t *testing.T) {
	runPtrNativeConfigCases(t, []ptrNativeConfigCase{
		{
			Name: "basic malloc never freed",
			Code: `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    *p = 1;
    return 0;
}
`,
			Rule:       `p as $focus` + extNativeRule,
			Want:       map[string]ptrNativeWant{"leak": {Min: 1}},
			WantAlerts: []string{"leak"},
		},
		{
			Name: "calloc never freed",
			Code: `
#include <stdlib.h>
int main() {
    int *p = (int*)calloc(1, sizeof(int));
    return 0;
}
`,
			Rule: `p as $focus` + extNativeRule,
			Want: map[string]ptrNativeWant{"leak": {Min: 1}},
		},
		{
			Name: "free then return is safe",
			Code: `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    free(p);
    return 0;
}
`,
			Rule: `p as $focus` + extNativeRule,
			Want: map[string]ptrNativeWant{"leak": {Min: 0, Max: 0}},
		},
		{
			Name: "if may-free still may leak",
			Code: `
#include <stdlib.h>
int main(int abrt) {
    int *p = (int*)malloc(sizeof(int));
    if (abrt) {
        free(p);
    }
    return 0;
}
`,
			Rule: `p as $focus` + extNativeRule,
			Want: map[string]ptrNativeWant{"leak": {Min: 1}},
		},
		{
			Name: "free in both branches is safe",
			Code: `
#include <stdlib.h>
int main(int cond) {
    int *p = (int*)malloc(sizeof(int));
    if (cond) {
        free(p);
    } else {
        free(p);
    }
    return 0;
}
`,
			Rule: `p as $focus` + extNativeRule,
			Want: map[string]ptrNativeWant{"leak": {Min: 0, Max: 0}},
		},
		{
			Name: "return ownership escape is safe",
			Code: `
#include <stdlib.h>
int *make(void) {
    int *p = (int*)malloc(sizeof(int));
    return p;
}
int main() {
    int *q = make();
    free(q);
    return 0;
}
`,
			Rule: `q as $focus` + extNativeRule,
			Want: map[string]ptrNativeWant{"leak": {Min: 0, Max: 0}},
		},
		{
			Name: "two allocs one leaked",
			Code: `
#include <stdlib.h>
int main() {
    int *pa = (int*)malloc(sizeof(int));
    int *pb = (int*)malloc(sizeof(int));
    free(pb);
    return 0;
}
`,
			Rule: memLeakScanRule,
			Want: map[string]ptrNativeWant{"leak": {Min: 1}},
		},
		{
			Name: "struct nested field mem leak",
			Code: `
#include <stdlib.h>
struct Wrapper { int *data; };
int main() {
    struct Wrapper *w = (struct Wrapper*)malloc(sizeof(struct Wrapper));
    w->data = (int*)malloc(sizeof(int));
    free(w);
    return 0;
}
`,
			Rule: memLeakScanRule,
			Want: map[string]ptrNativeWant{"leak": {Min: 1}},
		},
		{
			Name: "multilevel int** heap leak",
			Code: `
#include <stdlib.h>
int main() {
    int **pp = (int**)malloc(sizeof(int*));
    *pp = (int*)malloc(sizeof(int));
    return 0;
}
`,
			Rule: `
pp as $focus
` + extNativeRule + `
*pp as $inner
$inner<memLeak()> as $inner_leak
`,
			Want: map[string]ptrNativeWant{
				"leak":       {Min: 1},
				"inner_leak": {Min: 1},
			},
		},
		{
			Name: "target filter pa leaks pb freed",
			Code: `
#include <stdlib.h>
int main() {
    int *pa = (int*)malloc(sizeof(int));
    int *pb = (int*)malloc(sizeof(int));
    int *safe = (int*)malloc(sizeof(int));
    free(safe);
    free(pb);
    return 0;
}
`,
			Rule: `
pa as $pa
pb as $pb
safe as $safe
<memLeak(target=$pa)> as $leak_pa
*<memLeak(target=$pa)> as $leak_pa_star
$pa<memLeak()> as $leak_pa_recv
<memLeak(target=$pb)> as $leak_pb
<memLeak(target=$safe)> as $leak_safe
`,
			Want: map[string]ptrNativeWant{
				"leak_pa":      {Min: 1},
				"leak_pa_star": {Min: 1},
				"leak_pa_recv": {Min: 1},
				"leak_pb":      {Min: 0, Max: 0},
				"leak_safe":    {Min: 0, Max: 0},
			},
		},
	})
}

func TestC_NullCheck_Config(t *testing.T) {
	runPtrNativeConfigCases(t, []ptrNativeConfigCase{
		{
			Name: "bare if (p)",
			Code: `
#include <stdlib.h>
int main(int *p) {
    if (p) { *p = 1; }
    return 0;
}
`,
			Rule: nullCheckScanRule,
			Want: map[string]ptrNativeWant{"chk": {Min: 1}},
		},
		{
			Name: "if (p != 0)",
			Code: `
#include <stdlib.h>
int main(int *p) {
    if (p != 0) { *p = 1; }
    return 0;
}
`,
			Rule: nullCheckScanRule,
			Want: map[string]ptrNativeWant{"chk": {Min: 1}},
		},
		{
			Name: "if (p == 0)",
			Code: `
#include <stdlib.h>
int main(int *p) {
    if (p == 0) { return 1; }
    *p = 1;
    return 0;
}
`,
			Rule: nullCheckScanRule,
			Want: map[string]ptrNativeWant{"chk": {Min: 1}},
		},
		{
			Name: "if (!p)",
			Code: `
#include <stdlib.h>
int main(int *p) {
    if (!p) { return 1; }
    *p = 1;
    return 0;
}
`,
			Rule: nullCheckScanRule,
			Want: map[string]ptrNativeWant{"chk": {Min: 1}},
		},
		{
			Name: "no null check",
			Code: `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    *p = 1;
    free(p);
    return 0;
}
`,
			Rule: nullCheckScanRule,
			Want: map[string]ptrNativeWant{"chk": {Min: 0, Max: 0}},
		},
		{
			Name: "struct param nullCheck",
			Code: `
#include <stdlib.h>
struct Node { int x; };
int main(struct Node *p) {
    if (p != 0) { p->x = 1; }
    return 0;
}
`,
			Rule: `p as $focus` + extNativeRule,
			Want: map[string]ptrNativeWant{"chk": {Min: 1}},
		},
		{
			Name: "target filter pa and pb",
			Code: `
#include <stdlib.h>
int main(int *pa, int *pb) {
    if (pa) { *pa = 11; }
    if (pb == 0) { return 1; }
    *pb = 22;
    return 0;
}
`,
			Rule: `
pa as $pa
pb as $pb
<nullCheck(target=$pa)> as $chk_pa
$pb<nullCheck()> as $chk_pb
*<nullCheck()> as $chk_all
`,
			Want: map[string]ptrNativeWant{
				"chk_pa":  {Min: 1},
				"chk_pb":  {Min: 1},
				"chk_all": {Min: 2},
			},
		},
	})
}

func TestC_PointsTo_Aliases_Config(t *testing.T) {
	runPtrNativeConfigCases(t, []ptrNativeConfigCase{
		{
			Name: "int alias q=p pointsTo",
			Code: `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    int *q = p;
    int *r = (int*)malloc(sizeof(int));
    free(p);
    free(r);
    return 0;
}
`,
			Rule: `
p as $focus
q as $alias
r as $other
` + extNativeRule + `
$other<aliases(target=$focus)> as $other_alias
`,
			Want: map[string]ptrNativeWant{
				"pto":         {Min: 1},
				"alias_hit":   {Min: 1},
				"other_alias": {Min: 0, Max: 0},
			},
		},
		{
			Name: "struct alias chain",
			Code: `
#include <stdlib.h>
struct Node { int v; struct Node *next; };
int main() {
    struct Node *p = (struct Node*)malloc(sizeof(struct Node));
    struct Node *q = p;
    struct Node *r = (struct Node*)malloc(sizeof(struct Node));
    p->v = 1;
    free(p);
    free(r);
    return 0;
}
`,
			Rule: `
p as $focus
q as $alias
r as $other
` + extNativeRule + `
$other<aliases(target=$focus)> as $other_alias
`,
			Want: map[string]ptrNativeWant{
				"alias_hit":   {Min: 1},
				"other_alias": {Min: 0, Max: 0},
				"pto":         {Min: 1},
			},
		},
		{
			Name: "multilevel slot alias",
			Code: `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    int **slot = &p;
    int *q = *slot;
    free(p);
    return 0;
}
`,
			Rule: `
p as $focus
q as $alias
` + extNativeRule,
			Want: map[string]ptrNativeWant{
				"alias_hit": {Min: 1},
				"pto":       {Min: 1},
			},
		},
	})
}

func TestC_MemLeak_LifetimeAPI(t *testing.T) {
	code := `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    return 0;
}
`
	ssatest.CheckWithNameOnlyInMemory("", t, code, func(prog *ssaapi.Program) error {
		findings := lifetime.FindMemLeaks(prog.Program)
		require.Greater(t, len(findings), 0)
		has := false
		for _, f := range findings {
			if f.Kind == lifetime.KindLeak {
				has = true
			}
		}
		require.True(t, has)
		return nil
	}, ssaapi.WithLanguage(ssaconfig.C))
}

// TestC_MemLeak_Config_Ex — soft assertions for known analysis gaps.
func TestC_MemLeak_Config_Ex(t *testing.T) {
	runPtrNativeConfigCases(t, []ptrNativeConfigCase{
		{
			Name: "nested free wrapper then no leak",
			Code: `
#include <stdlib.h>
void freep(int *p) { free(p); }
int main() {
    int *p = (int*)malloc(sizeof(int));
    freep(p);
    return 0;
}
`,
			Rule: memLeakScanRule,
			Want: map[string]ptrNativeWant{"leak": {Min: 0, Max: 0}},
			Soft: true,
		},
		{
			Name: "early return without free is leak",
			Code: `
#include <stdlib.h>
int main(int c) {
    int *p = (int*)malloc(sizeof(int));
    if (c) { return 1; }
    free(p);
    return 0;
}
`,
			Rule: memLeakScanRule,
			Want: map[string]ptrNativeWant{"leak": {Min: 1}},
			Soft: true,
		},
		{
			Name: "alloc in loop body freed is safe",
			Code: `
#include <stdlib.h>
int main() {
    int i;
    for (i = 0; i < 3; i++) {
        int *p = (int*)malloc(sizeof(int));
        *p = 1;
        free(p);
    }
    return 0;
}
`,
			Rule: memLeakScanRule,
			Want: map[string]ptrNativeWant{"leak": {Min: 0, Max: 0}},
			Soft: true,
		},
	})
}

// ---- from lifetime_query_syntaxflow_test.go ----
// Query natives: heapAlloc, freeCall, derefSite, doubleFree.
const queryNativeRule = `
$focus<heapAlloc()> as $alloc
$focus<freeCall()> as $free
$focus<doubleFree()> as $df
$focus<derefSite()> as $deref
alert $df for { level: "high", risk: "double-free" }
`

// Integration rule: all pointer natives on $focus / $alias.
const allPointerNativesRule = `
$focus<heapAlloc()> as $alloc
$focus<freeCall()> as $free
$focus<doubleFree()> as $df
$focus<uaf()> as $uaf
$focus<npd()> as $npd
$focus<memLeak()> as $leak
$focus<derefSite()> as $deref
$focus<pointsTo()> as $pto
$focus<nullCheck()> as $chk
$alias<aliases(target=$focus)> as $alias_hit

alert $uaf for { level: "high", risk: "use-after-free" }
alert $df for { level: "high", risk: "double-free" }
alert $npd for { level: "high", risk: "null-pointer-deref" }
alert $leak for { level: "low", risk: "memory-leak" }
`

type ptrNativeWant struct {
	Min int // < 0 skips check; 0 with Max 0 means exactly empty
	Max int // 0 means no upper bound
}

type ptrNativeConfigCase struct {
	Name       string
	Code       string
	Rule       string
	Want       map[string]ptrNativeWant
	Contain    map[string][]string
	Absent     map[string][]string
	WantAlerts []string
	Soft       bool
}

func runPtrNativeConfigCase(t *testing.T, tc ptrNativeConfigCase) {
	t.Helper()
	ssatest.CheckWithNameOnlyInMemory("", t, tc.Code, func(prog *ssaapi.Program) error {
		res, err := prog.SyntaxFlowWithError(tc.Rule)
		require.NoError(t, err, tc.Name)
		for varName, want := range tc.Want {
			if want.Min < 0 {
				continue
			}
			got := res.GetValues(varName).Len()
			if tc.Soft {
				if want.Min == 0 && want.Max == 0 && got != 0 {
					t.Logf("gap [%s]: %s should be empty, got %d", tc.Name, varName, got)
					continue
				}
				if want.Min > 0 && got < want.Min {
					t.Logf("gap [%s]: %s min want %d got %d", tc.Name, varName, want.Min, got)
					continue
				}
				if want.Max > 0 && got > want.Max {
					t.Logf("gap [%s]: %s max want %d got %d", tc.Name, varName, want.Max, got)
				}
				continue
			}
			if want.Min == 0 && want.Max == 0 {
				require.Equal(t, 0, got, "%s: %s should be empty", tc.Name, varName)
				continue
			}
			require.GreaterOrEqual(t, got, want.Min, "%s: %s min", tc.Name, varName)
			if want.Max > 0 {
				require.LessOrEqual(t, got, want.Max, "%s: %s max", tc.Name, varName)
			}
		}
		for varName, subs := range tc.Contain {
			if len(subs) == 0 {
				continue
			}
			if tc.Soft {
				if res.GetValues(varName).Len() == 0 {
					t.Logf("gap [%s]: cannot check contain for empty %s", tc.Name, varName)
					continue
				}
				all := res.GetValues(varName).String()
				for _, sub := range subs {
					if !strings.Contains(all, sub) {
						t.Logf("gap [%s]: %s should contain %q", tc.Name, varName, sub)
					}
				}
				continue
			}
			ssatest.CompareResult(t, true, res, map[string][]string{varName: subs})
		}
		for varName, subs := range tc.Absent {
			all := res.GetValues(varName).String()
			for _, s := range subs {
				if tc.Soft && res.GetValues(varName).Len() == 0 {
					continue
				}
				if tc.Soft && strings.Contains(all, s) {
					t.Logf("gap [%s]: %s unexpectedly contains %q", tc.Name, varName, s)
					continue
				}
				require.NotContains(t, all, s, "%s: %s should not contain %q", tc.Name, varName, s)
			}
		}
		if len(tc.WantAlerts) > 0 {
			alerts := res.GetAlertVariables()
			for _, a := range tc.WantAlerts {
				require.Contains(t, alerts, a, "%s: alert %s", tc.Name, a)
			}
		}
		return nil
	}, ssaapi.WithLanguage(ssaconfig.C))
}

func runPtrNativeConfigCases(t *testing.T, cases []ptrNativeConfigCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			runPtrNativeConfigCase(t, tc)
		})
	}
}

// lifetime_query_syntaxflow_test.go — query natives category.
func TestC_LifetimeQuery_Config(t *testing.T) {
	runPtrNativeConfigCases(t, []ptrNativeConfigCase{
		{
			Name: "int double-free query natives",
			Code: `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    *p = 1;
    free(p);
    free(p);
    return 0;
}
`,
			Rule: `
p as $focus
` + queryNativeRule,
			Want: map[string]ptrNativeWant{
				"alloc": {Min: 1},
				"free":  {Min: 1},
				"df":    {Min: 1},
			},
			WantAlerts: []string{"df"},
		},
		{
			Name: "int single free safe",
			Code: `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    free(p);
    return 0;
}
`,
			Rule: `
p as $focus
` + queryNativeRule,
			Want: map[string]ptrNativeWant{
				"alloc": {Min: 1},
				"free":  {Min: 1},
				"df":    {Min: 0, Max: 0},
			},
		},
		{
			Name: "int alias double-free q=p",
			Code: `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    int *q = p;
    free(p);
    free(q);
    return 0;
}
`,
			Rule: `
p as $focus
` + queryNativeRule,
			Want: map[string]ptrNativeWant{
				"df":   {Min: 1},
				"free": {Min: 1},
			},
			WantAlerts: []string{"df"},
		},
		{
			Name: "struct pointer double-free",
			Code: `
#include <stdlib.h>
struct Box { int v; };
int main() {
    struct Box *p = (struct Box*)malloc(sizeof(struct Box));
    free(p);
    free(p);
    return 0;
}
`,
			Rule: `
p as $focus
` + queryNativeRule,
			Want: map[string]ptrNativeWant{
				"alloc": {Min: 1},
				"df":    {Min: 1},
			},
		},
		{
			Name: "struct nested field freeCall on inner",
			Code: `
#include <stdlib.h>
struct Wrapper { int *data; };
int main() {
    struct Wrapper *w = (struct Wrapper*)malloc(sizeof(struct Wrapper));
    w->data = (int*)malloc(sizeof(int));
    free(w->data);
    *w->data = 99;
    free(w);
    return 0;
}
`,
			Rule: `
w as $focus
` + queryNativeRule + `
*<heapAlloc()> as $all_alloc
*<freeCall()> as $free_all
`,
			Want: map[string]ptrNativeWant{
				"alloc":     {Min: 1},
				"all_alloc": {Min: 2},
				"free_all":  {Min: 2},
			},
		},
		{
			Name: "multilevel int** deref after free",
			Code: `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    int **pp = &p;
    *p = 1;
    free(p);
    **pp = 2;
    return 0;
}
`,
			Rule: `
p as $focus
` + queryNativeRule,
			Want: map[string]ptrNativeWant{
				"alloc": {Min: 1},
				"free":  {Min: 1},
				"deref": {Min: 1},
			},
		},
		{
			Name: "star target filter pa vs pb",
			Code: `
#include <stdlib.h>
int main() {
    int *pa = (int*)malloc(sizeof(int));
    int *pb = (int*)malloc(sizeof(int));
    free(pa);
    free(pa);
    free(pb);
    return 0;
}
`,
			Rule: `
pa as $pa
pb as $pb
*<doubleFree(target=$pa)> as $df_pa
*<doubleFree(target=$pb)> as $df_pb
*<heapAlloc(target=$pa)> as $alloc_pa
*<freeCall(target=$pa)> as $free_pa
*<doubleFree(target=$missing)> as $df_missing
`,
			Want: map[string]ptrNativeWant{
				"df_pa":      {Min: 1},
				"df_pb":      {Min: 0, Max: 0},
				"alloc_pa":   {Min: 1},
				"free_pa":    {Min: 1},
				"df_missing": {Min: 0, Max: 0},
			},
		},
		{
			Name: "receiver chain heapAlloc freeCall",
			Code: `
#include <stdlib.h>
int main() {
    int *pa = (int*)malloc(sizeof(int));
    int *pb = (int*)malloc(sizeof(int));
    free(pa);
    free(pa);
    free(pb);
    return 0;
}
`,
			Rule: `
pa as $pa
$pa<heapAlloc()> as $alloc
$pa<freeCall()> as $free
$pa<doubleFree()> as $df
`,
			Want: map[string]ptrNativeWant{
				"alloc": {Min: 1},
				"free":  {Min: 1},
				"df":    {Min: 1},
			},
		},
		{
			Name: "derefSite target filter",
			Code: `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    int x = *p;
    free(p);
    return x;
}
`,
			Rule: `
p as $p
*<derefSite()> as $d_all
<derefSite(target=$p)> as $d_tgt
`,
			Want: map[string]ptrNativeWant{
				"d_all": {Min: 1},
				"d_tgt": {Min: 1},
			},
		},
	})
}

func TestC_LifetimeQuery_AlertConfig(t *testing.T) {
	runPtrNativeConfigCase(t, ptrNativeConfigCase{
		Name: "alert double-free with target",
		Code: `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    free(p);
    free(p);
    return 0;
}
`,
		Rule: `
p as $focus
` + queryNativeRule + `
alert $df for { level: "high", risk: "double-free" }
`,
		Want: map[string]ptrNativeWant{
			"df":    {Min: 1},
			"alloc": {Min: 1},
		},
		WantAlerts: []string{"df"},
	})
}

func TestC_LifetimeQuery_LifetimeAPI(t *testing.T) {
	code := `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    *p = 1;
    free(p);
    free(p);
    return 0;
}
`
	ssatest.CheckWithNameOnlyInMemory("", t, code, func(prog *ssaapi.Program) error {
		require.Greater(t, len(lifetime.ListHeapAllocs(prog.Program)), 0)
		require.Greater(t, len(lifetime.ListFreeCalls(prog.Program)), 0)
		return nil
	}, ssaapi.WithLanguage(ssaconfig.C))
}

// TestC_PointerNative_All_Config — integration: all pointer natives in one config rule.
func TestC_PointerNative_All_Config(t *testing.T) {
	runPtrNativeConfigCases(t, []ptrNativeConfigCase{
		{
			Name: "dashboard leak + double-free",
			Code: `
#include <stdlib.h>
int main() {
    int *leak = (int*)malloc(sizeof(int));
    int *df = (int*)malloc(sizeof(int));
    free(df);
    free(df);
    return 0;
}
`,
			Rule: `
*<heapAlloc()> as $alloc
*<freeCall()> as $free
*<doubleFree()> as $df
*<memLeak()> as $leak
*<uaf()> as $uaf
alert $df for { level: "high", risk: "double-free" }
alert $leak for { level: "low", risk: "memory-leak" }
`,
			Want: map[string]ptrNativeWant{
				"alloc": {Min: 2},
				"free":  {Min: 2},
				"df":    {Min: 1},
				"leak":  {Min: 1},
				"uaf":   {Min: 1},
			},
			WantAlerts: []string{"df", "leak"},
		},
		{
			Name: "struct + multilevel all natives on focus",
			Code: `
#include <stdlib.h>
struct Node { int v; struct Node *next; };
int main() {
    struct Node *p = (struct Node*)malloc(sizeof(struct Node));
    struct Node *q = p;
    int **slot = &p;
    p->v = 1;
    free(p);
    q->v = 2;
    **slot = 3;
    return 0;
}
`,
			Rule: `
p as $focus
q as $alias
` + allPointerNativesRule,
			Want: map[string]ptrNativeWant{
				"alloc":     {Min: 1},
				"free":      {Min: 1},
				"uaf":       {Min: 1},
				"alias_hit": {Min: 1},
				"pto":       {Min: 1},
			},
			WantAlerts: []string{"uaf"},
		},
		{
			Name: "uaf kind filter",
			Code: `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    free(p);
    free(p);
    return 0;
}
`,
			Rule: `
*<uaf(kind="double-free")> as $df
*<doubleFree()> as $df2
`,
			Want: map[string]ptrNativeWant{
				"df":  {Min: 1},
				"df2": {Min: 1},
			},
		},
	})
}

// TestC_LifetimeNative_FilterAnchorBits locks ?{} / func?(...) usage of
// lifetime natives: results must carry per-receiver anchor bits so OpFilter
// can map derived values back to the call/value list (missing bits is CriticalError).
func TestC_LifetimeNative_FilterAnchorBits(t *testing.T) {
	const sinkPrefix = `
#include <stdlib.h>
void sink(int *p) {}
`
	runPtrNativeConfigCases(t, []ptrNativeConfigCase{
		{
			Name: "heapAlloc filter keeps only heap-arg call",
			Code: sinkPrefix + `
int main() {
    int *heap = (int*)malloc(sizeof(int));
    int stack = 0;
    int *sp = &stack;
    sink(heap);
    sink(sp);
    return 0;
}
`,
			Rule: `sink?(* #-> <heapAlloc()>) as $hit`,
			Want: map[string]ptrNativeWant{"hit": {Min: 1, Max: 1}},
		},
		{
			Name: "freeCall filter keeps only later-freed pointer's call",
			Code: sinkPrefix + `
int main() {
    int *pa = (int*)malloc(sizeof(int));
    int *pb = (int*)malloc(sizeof(int));
    *pb = 0;
    free(pa);
    sink(pa);
    sink(pb);
    return 0;
}
`,
			Rule: `sink?(* #-> <freeCall()>) as $hit`,
			Want: map[string]ptrNativeWant{"hit": {Min: 1, Max: 1}},
		},
		{
			Name: "doubleFree filter keeps only double-freed pointer's free",
			Code: sinkPrefix + `
int main() {
    int *pa = (int*)malloc(sizeof(int));
    int *pb = (int*)malloc(sizeof(int));
    *pb = 0;
    free(pa);
    free(pa);
    free(pb);
    return 0;
}
`,
			Rule: `free?(* #-> <doubleFree()>) as $hit`,
			Want: map[string]ptrNativeWant{"hit": {Min: 1, Max: 2}},
		},
		{
			Name: "npd filter keeps only null-deref pointer's call",
			Code: `
#include <stdlib.h>
struct Node { int x; };
void sink(struct Node *p) {}
int main() {
    struct Node *pa = 0;
    struct Node *pb = (struct Node*)malloc(sizeof(struct Node));
    pb->x = 0;
    sink(pa);
    sink(pb);
    pa->x = 11;
    return 0;
}
`,
			Rule: `sink?(* #-> <npd()>) as $hit`,
			Want: map[string]ptrNativeWant{"hit": {Min: 1, Max: 1}},
		},
		{
			Name: "memLeak filter keeps only leaked pointer's call",
			Code: sinkPrefix + `
int main() {
    int *leak = (int*)malloc(sizeof(int));
    int *ok = (int*)malloc(sizeof(int));
    *ok = 0;
    free(ok);
    sink(leak);
    sink(ok);
    return 0;
}
`,
			Rule: `sink?(* #-> <memLeak()>) as $hit`,
			Want: map[string]ptrNativeWant{"hit": {Min: 1, Max: 1}},
		},
		{
			Name: "nullCheck filter keeps only checked pointer's call",
			Code: sinkPrefix + `
int main() {
    int *pa = (int*)malloc(sizeof(int));
    int *pb = (int*)malloc(sizeof(int));
    *pb = 0;
    if (pa) { *pa = 1; }
    sink(pa);
    sink(pb);
    return 0;
}
`,
			Rule: `sink?(* #-> <nullCheck()>) as $hit`,
			Want: map[string]ptrNativeWant{"hit": {Min: 1, Max: 1}},
		},
		{
			Name: "pointsTo filter keeps pointer arguments",
			Code: sinkPrefix + `
int main() {
    int *heap = (int*)malloc(sizeof(int));
    int stack = 0;
    int *sp = &stack;
    sink(heap);
    sink(sp);
    return 0;
}
`,
			Rule: `sink?(* #-> <pointsTo()>) as $hit`,
			Want: map[string]ptrNativeWant{"hit": {Min: 2, Max: 2}},
		},
		{
			Name: "aliases filter keeps only aliasing pointer",
			Code: `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    int *q = p;
    int *r = (int*)malloc(sizeof(int));
    *r = 0;
    return 0;
}
`,
			Rule: `
p as $p
q as $q
r as $r
$p + $r as $both
$both ?{ <aliases(target=$q)> } as $hit
`,
			Want: map[string]ptrNativeWant{"hit": {Min: 1, Max: 1}},
		},
		{
			Name: "derefSite filter keeps only deref'd pointer's call",
			Code: sinkPrefix + `
int main() {
    int *pa = (int*)malloc(sizeof(int));
    int *pb = (int*)malloc(sizeof(int));
    *pb = 0;
    int x = *pa;
    sink(pa);
    sink(pb);
    return 0;
}
`,
			Rule: `sink?(* #-> <derefSite()>) as $hit`,
			Want: map[string]ptrNativeWant{"hit": {Min: 1, Max: 1}},
		},
		{
			Name: "safe heapAlloc filter is empty not CriticalError",
			Code: sinkPrefix + `
int main() {
    int stack = 0;
    int *sp = &stack;
    sink(sp);
    return 0;
}
`,
			Rule: `sink?(* #-> <heapAlloc()>) as $hit`,
			Want: map[string]ptrNativeWant{"hit": {Min: 0, Max: 0}},
		},
	})
}

func requireAuditGraph(t *testing.T, vals ssaapi.Values, wantLabel string) {
	t.Helper()
	require.Greater(t, vals.Len(), 0, "expected hits to draw an audit graph")
	found := false
	for _, v := range vals {
		preds := v.GetPredecessors()
		require.NotEmpty(t, preds, "no predecessors on %s", v.String())
		info := v.GetGraphInfo()
		require.NotNil(t, info)
		require.Greater(t, len(info.GraphInfo), 1, "audit graph should have more than the alert node for %s", v.String())
		for _, p := range preds {
			if p != nil && p.Info.Label == wantLabel {
				found = true
			}
		}
	}
	require.True(t, found, "missing predecessor label %q on %s", wantLabel, vals.String())
}

// TestC_LifetimeNative_AuditGraph locks IRify "Syntax Flow 审计过程":
// native-call results must hang predecessors, and func?() must copy the
// condition chain onto the kept Call (OpFilter does not otherwise walk dataflow).
func TestC_LifetimeNative_AuditGraph(t *testing.T) {
	const code = `
#include <stdlib.h>
int main() {
    int *p = (int*)malloc(sizeof(int));
    *p = 10;
    free(p);
    *p = 20;
    return 0;
}
`
	ssatest.CheckWithNameOnlyInMemory("", t, code, func(prog *ssaapi.Program) error {
		res, err := prog.SyntaxFlowWithError(`*<uaf()> as $uaf`)
		require.NoError(t, err)
		requireAuditGraph(t, res.GetValues("uaf"), "uaf:free")

		res, err = prog.SyntaxFlowWithError(`
p as $p
$p<heapAlloc()> as $alloc
`)
		require.NoError(t, err)
		requireAuditGraph(t, res.GetValues("alloc"), "heapAlloc")

		res, err = prog.SyntaxFlowWithError(`free?(* #-> <uaf()>) as $hit`)
		require.NoError(t, err)
		requireAuditGraph(t, res.GetValues("hit"), "filter")
		return nil
	}, ssaapi.WithLanguage(ssaconfig.C))
}
