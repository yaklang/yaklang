package ssaapi_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

// Selecting a field through a concrete implementation must preserve the
// argument slot and instance, also when a second object holds the other value.
func TestDispatchFieldFlow(t *testing.T) {
	for _, tc := range []struct {
		lang  ssaconfig.Language
		files map[string]string
	}{
		{ssaconfig.GO, map[string]string{
			"main.go": `package main
func origin() int {return 8}
func observe(int){}
func main(){src:=origin();var r Reader=Port{}; p:=Point{LEFT,RIGHT}; observe(r.Read(p))}
`,
			"model.go": `package main
type Point struct{X,Y int}
type Reader interface{Read(Point) int}
type Port struct{}
func (Port) Read(p Point)int{return p.FIELD}
`,
		}},
		{ssaconfig.JAVA, map[string]string{
			"Demo.java": `class Demo{
 static int origin(){return 8;}
 static void observe(int x){}
 void run(){int src=origin();Reader r=new Port();Point p=new Point(LEFT,RIGHT);observe(r.read(p));}
}`,
			"Port.java": `interface Reader{int read(Point p);}
class Port implements Reader{public int read(Point p){return p.FIELD;}}`,
			"Point.java": `class Point{int X,Y;Point(int a,int b){this.X=a;this.Y=b;}}`,
		}},
		{ssaconfig.CSHARP, map[string]string{
			"Demo.cs": `public class Demo{
 public static int origin(){return 8;}
 public static void observe(int v){}
 public void Run(){int src=origin(); Reader r=new Port(); var p=new Point(LEFT,RIGHT); observe(r.Read(p));}
}`,
			"Port.cs": `public interface Reader { int Read(Point p); }
public class Port : Reader {public int Read(Point p){return p.FIELD;}}`,
			"Point.cs": `public class Point{public int X,Y;public Point(int a,int b){X=a;Y=b;}}`,
		}},
		{ssaconfig.PYTHON, map[string]string{
			"main.py": `from geom.point import Point
from logic import Port
def origin(): return 8
def observe(x): pass
def run():
    src=origin()
    r=Port()
    p=Point(LEFT,RIGHT)
    observe(r.read(p))
run()
`,
			"geom/point.py": `class Point:
    def __init__(self,a,b):
        self.X=a
        self.Y=b
`,
			"logic.py": `class Reader:
    def read(self,p): return 0
class Port(Reader):
    def read(self,p): return p.FIELD
`,
		}},
		{ssaconfig.KOTLIN, map[string]string{
			"Demo.kt": `package app
import geom.Point
import logic.*
fun origin()=8
fun observe(x:Int){}
fun run(){
 val src=origin()
 val r:Reader=Port()
 val p=Point(LEFT,RIGHT)
 observe(r.read(p))
}
`,
			"geom/Point.kt": `package geom
data class Point(val X:Int,val Y:Int)
`,
			"logic/Port.kt": `package logic
import geom.Point
interface Reader { fun read(p:Point):Int }
class Port:Reader{ override fun read(p:Point):Int=p.FIELD }
`,
		}},
		{ssaconfig.SCALA, map[string]string{
			"Demo.scala": `package app
import geom.Point
import logic.*
object Demo{
 def origin():Int=8
 def observe(x:Int):Unit=()
 def run():Unit={val src=origin();val r:Reader=new Port();val p=Point(LEFT,RIGHT);observe(r.read(p))}
}`,
			"geom/Point.scala": `package geom
case class Point(X:Int,Y:Int)`,
			"logic/Port.scala": `package logic
import geom.Point
trait Reader{ def read(p:Point):Int }
class Port extends Reader{def read(p:Point):Int=p.FIELD}
`,
		}},
		{ssaconfig.RUST, map[string]string{
			"lib.rs": `mod geom;mod logic;
use geom::Point;
use logic::{Reader, Port as Input};
fn origin()->i32 {8}
fn observe(x:i32){}
pub fn run(){let src=origin();let r=Input;let p=Point{X:LEFT,Y:RIGHT};observe(r.read(&p));}
`,
			"geom.rs": `pub struct Point{pub X:i32,pub Y:i32}`,
			"logic.rs": `use crate::geom::Point;
pub trait Reader{fn read(&self,p:&Point)->i32;}
pub struct Port;
impl Reader for Port{fn read(&self,p:&Point)->i32{p.FIELD}}`,
		}},
	} {
		for _, field := range []string{"X", "Y"} {
			for _, want := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%s/%t", tc.lang, field, want), func(t *testing.T) {
					left, right := "src", "5"
					if (field == "X") != want {
						left, right = right, left
					}
					files := make(map[string]string, len(tc.files))
					for f, code := range tc.files {
						files[f] = strings.NewReplacer("LEFT", left, "RIGHT", right, "FIELD", field).Replace(code)
					}
					flow.CheckFiles(t, tc.lang, files, want, flow.Backward, flow.Forward)
				})
			}
		}
	}
}

// A pointer argument may be formed before the compiler sees the body.
// Keep the field projection through an implicit dereference and a relay.
func TestForwardDeclaredPointerField(t *testing.T) {
	for _, lang := range []ssaconfig.Language{ssaconfig.C, ssaconfig.CPP} {
		for _, selector := range []string{"p->first", "p->second", "(*p).first", "(*p).second"} {
			for _, want := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%s/%t", lang, selector, want), func(t *testing.T) {
					a, b := "origin()", "0"
					if strings.HasSuffix(selector, "first") != want {
						a, b = b, a
					}
					header := `typedef struct Pair { int first; int second; } Pair;
int read_field(const Pair *p);
`
					entry := fmt.Sprintf(`#include "pair.h"
int origin(void){return 8;}
void observe(int x){}
int relay(int y){return y;}
int main(void){
 Pair pair={%s,%s};
 observe(relay(read_field(&pair)));
 return 0;
}
`, a, b)
					body := fmt.Sprintf(`#include "pair.h"
int read_field(const Pair *p){return %s;}
`, selector)
					suffix := string(lang)
					flow.CheckFiles(t, lang, map[string]string{"pair.h": header, "main." + suffix: entry, "reader." + suffix: body}, want, flow.Backward, flow.Forward)
				})
			}
		}
	}
}
