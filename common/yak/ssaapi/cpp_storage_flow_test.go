package ssaapi_test

import (
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

const cppValueEndpoints = `int origin(){ return 7; }
void observe(int x){}
`

// Exchange the inputs without changing the expression or its overload.
// Both queries must still find the source and sink in negative cases.
func TestCppStorageFlow(t *testing.T) {
	const pair = `struct Pair { int a,b; };`
	for _, tc := range []struct{ name, decl, body string }{
		{"block shadow", "", `int x=FIRST; {int x=SECOND;} observe(x);`},
		{"pointer chain", "", `int x=SECOND; int *p=&x; int **q=&p; **q=FIRST; observe(x);`},
		{"read after direct store", "", `int x=SECOND; int *p=&x; x=FIRST; observe(*p);`},
		{"outer reference", "", `int x=0; int &r=x; {int x=SECOND; r=FIRST;} observe(x);`},
		{"reference argument", `void put(int &x,int n){x=n;}`, `int x=SECOND; put(x,FIRST); observe(x);`},
		{"pointer argument", `void put(int *x,int n){*x=n;}`, `int x=SECOND; put(&x,FIRST); observe(x);`},
		{"constant subscript", "", `int a[2]; a[1]=SECOND; a[1]=FIRST; observe(a[1]);`},
		{"offset", "", `int a[2]; a[0]=SECOND; *(a+1)=FIRST; observe(a[1]);`},
		{"aggregate", pair, `Pair a={SECOND,FIRST}; observe(a.b);`},
		{"field pointer", pair, `Pair a; a.b=SECOND; int *p=&a.b; *p=FIRST; observe(a.b);`},
		{"field reference", pair, `Pair a; a.b=SECOND; int &r=a.b; r=FIRST; observe(a.b);`},
		{"value copy", pair, `Pair a; a.b=FIRST; Pair b=a; a.b=SECOND; observe(b.b);`},
		{"reference copy", pair, `Pair a; a.b=SECOND; Pair &b=a; a.b=FIRST; observe(b.b);`},
		{"nested storage", pair + `struct Item{Pair p;};`, `Item x,y; x.p.a=FIRST; y.p.a=SECOND; observe(x.p.a);`},
		{"receiver", `struct Box{int x; int get(){return x;} };`, `Box a,b; a.x=FIRST; b.x=SECOND; int y=b.get(); observe(a.get());`},
		{"write only", `struct Box{int x; void put(int n){this->x=n;} int get(){return x;} };`, `Box a; a.x=SECOND; a.put(FIRST); observe(a.get());`},
		{"read modify write", `struct Box{int x,y; void add(int n){x+=n;} int get(){return x;} };`, `Box a; a.x=FIRST; a.y=SECOND; a.add(2); observe(a.get());`},
		{"member operator", `struct Box{int x; Box operator+(const Box &r) const {return Box{r.x};} };`, `Box a{SECOND}, b{FIRST}; Box c=a+b; observe(c.x);`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, source := range []string{"FIRST", "SECOND"} {
				t.Run(source, func(t *testing.T) {
					body := strings.ReplaceAll(tc.body, source, "origin()")
					body = strings.NewReplacer("FIRST", "5", "SECOND", "8").Replace(body)
					code := cppValueEndpoints + tc.decl + "\nint main(){" + body + "}"
					checkObservedQueries(t, ssaconfig.CPP, "main.cpp", code, source == "FIRST", observedFlowQuery, forwardObservedQuery)
				})
			}
		})
	}
}

func TestCppKnownReceiver(t *testing.T) {
	for _, kind := range []string{"virtual", "hidden"} {
		for _, source := range []string{"base", "derived"} {
			t.Run(kind+"/"+source, func(t *testing.T) {
				x, y := "origin()", "1"
				if source == "derived" {
					x, y = y, x
				}
				modifier := ""
				if kind == "virtual" {
					modifier = "virtual "
				}
				code := cppValueEndpoints + `struct Base{` + modifier + `int value(){return ` + x + `;} };
struct Other : Base {int value(){return ` + y + `;} };
int main(){Other o; Base *p=&o; observe(p->value());}`
				checkObservedQueries(t, ssaconfig.CPP, "main.cpp", code, (kind == "virtual") == (source == "derived"), observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

// Rename the definition file so the parser can see either definition or
// declaration first. A same-named file-local definition must stay separate.
func TestCppPrototypeFlow(t *testing.T) {
	for _, provider := range []string{"a.cpp", "z.cpp"} {
		for _, pass := range []bool{true, false} {
			answer, ignore := "x", "1"
			if !pass {
				answer, ignore = ignore, answer
			}
			t.Run(provider+"/"+answer, func(t *testing.T) {
				files := map[string]string{
					"m.cpp": cppValueEndpoints + `int relay(const int); int relay(bool);
int main(){observe(relay(origin()));}`,
					provider: `int relay(int x){return ` + answer + `;}
int relay(bool x){return ` + ignore + `;}`,
					"local.cpp": `static int relay(int x){return ` + ignore + `;} int other(){return relay(8);}`,
				}
				checkObservedFiles(t, ssaconfig.CPP, files, pass, observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

func TestCppPairComponents(t *testing.T) {
	for _, tc := range []struct{ name, decl, body string }{
		{"default", "", `std::pair<int,int> a; a.first=SECOND; a.second=FIRST; observe(a.second);`},
		{"brace", "", `std::pair<int,int> a{FIRST, SECOND}; observe(a.first);`},
		{"paren", "", `std::pair<int,int> a(SECOND,FIRST); observe(a.second);`},
		{"copy", "", `std::pair<int,int> a={FIRST,0}; auto b=a; a.first=SECOND; observe(b.first);`},
		{"factory", "", `auto a=std::make_pair(SECOND,FIRST); observe(a.second);`},
		{"type alias", "using Values=std::pair<int,int>;", `Values a{SECOND,FIRST}; observe(a.second);`},
		{"write", "", `std::pair<int,int> a{SECOND,4}; a.first=FIRST; observe(a.first);`},
		{"homonym", "struct pair{ int second,first; };", `pair a{FIRST,SECOND}; observe(a.second);`},
		{"independent", "", `std::pair<int,int> a{FIRST,0}; std::pair<int,int> b{SECOND,1}; observe(a.first);`},
		{"alias", "", `std::pair<int,int> a{SECOND,0}; auto &b=a; b.first=FIRST; observe(a.first);`},
	} {
		for _, source := range []string{"FIRST", "SECOND"} {
			t.Run(tc.name+"/"+source, func(t *testing.T) {
				body := strings.NewReplacer(source, "origin()").Replace(tc.body)
				body = strings.NewReplacer("FIRST", "3", "SECOND", "5").Replace(body)
				code := "#include <utility>\n" + cppValueEndpoints + tc.decl + "\nint main(){" + body + "}"
				checkObservedQueries(t, ssaconfig.CPP, "p.cpp", code, source == "FIRST", observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

func TestCppAssociatedNamespace(t *testing.T) {
	for _, sig := range []string{"Token t", "const Token &t", "Token &t"} {
		for _, ns := range []string{"left", "right"} {
			t.Run(sig+"/"+ns, func(t *testing.T) {
				code := cppValueEndpoints + `
namespace left {struct Token {int value;}; int read(SIGNATURE){return t.value;}}
namespace right {struct Token {int value;}; int read(SIGNATURE){return 0;}}
int main(){ NS::Token item{origin()}; observe(read(item)); }`
				code = strings.NewReplacer("SIGNATURE", sig, "NS", ns).Replace(code)
				checkObservedQueries(t, ssaconfig.CPP, "use.cpp", code, ns == "left", observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}
