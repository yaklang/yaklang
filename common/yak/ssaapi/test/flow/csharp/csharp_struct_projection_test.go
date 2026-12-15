package csharp_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssa/ssadb"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

const csharpCell = `public struct Cell {
 public int First, Second, Tag;
 public int Read() {return (First * Second) + First;}
 public void Fill(){ First=4; First=7; }
 public void SetOther(){ Second=11; }
}
public struct Pair {
 public Cell Left, Right;
 public int Read() {return this.Left.Read()-Right.Read();}
 public void Fill(){ Left.Fill(); Right.Fill(); }
 public void SetOther(){ this.Left.SetOther(); Right.SetOther(); }
}
`
const csharpEntry = `public class Inspect {
 public static int origin(){return 3;}
 public static void observe(int n) {}
 public static int Lookup(Pair value){return value.Read();}
 public static int Pass(Pair value){return Lookup(value);}
 public static void Main(){
  Pair pair=new Pair();
  Pair different=new Pair();
  pair.Left.Second=5;
  %s
 }
}`

func TestCSharpValueReceiverSnapshots(t *testing.T) {
	for _, c := range []struct {
		name string
		body string
		want bool
	}{
		{"live", "pair.Left.First=origin(); observe(pair.Read());", true},
		{"spare", "pair.Left.Tag=origin(); observe(pair.Read());", false},
		{"through_parameter", "pair.Right.First=origin(); observe(Pass(pair));", true},
		{"parameter_sibling", "pair.Left.Tag=origin(); observe(Pass(pair));", false},
		{"overwrite", "pair.Left.First=origin(); pair.Fill(); observe(pair.Left.First);", false},
		{"before_write", "pair.Right.First=origin(); int got=pair.Read(); pair.Fill(); observe(got);", true},
		{"other_receiver", "different.Left.First=origin(); pair.Fill(); observe(different.Left.First);", true},
		{"deep_copy", "pair.Left.First=origin(); Pair another=pair; another.Fill(); observe(pair.Read());", true},
		{"fresh_copy", "Pair another=pair; another.Right.First=origin(); observe(pair.Read());", false},
		{"parenthesized", "int x=origin();int y=5;observe((x*y));", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			files := map[string]string{"Types.cs": csharpCell, "Inspect.cs": fmt.Sprintf(csharpEntry, c.body)}
			flow.CheckFiles(t, ssaconfig.CSHARP, files, c.want, flow.Backward, flow.Forward)
		})
	}
}

func TestCSharpDeferredStructStores(t *testing.T) {
	code := csharpCell + fmt.Sprintf(csharpEntry, `pair.Fill(); pair.SetOther(); Pair other=pair;
 pair.Right.First=19; observe(other.Right.First);
 inspectSecond(other.Right.Second); inspectFirst(pair.Right.First);`)
	code = strings.Replace(code, "public static void Main()", "public static void inspectFirst(int n){} public static void inspectSecond(int n){} public static void Main()", 1)
	for _, reload := range []bool{false, true} {
		t.Run(fmt.Sprint(reload), func(t *testing.T) {
			name := ""
			if reload {
				name = uuid.NewString()
				defer ssadb.DeleteProgram(ssadb.GetDB(), name)
			}
			prog, err := ssaapi.Parse(code, ssaapi.WithLanguage(ssaconfig.CSHARP), ssaapi.WithMemory(!reload), ssaapi.WithProgramName(name), ssaapi.WithEnableCache(false))
			require.NoError(t, err)
			defer prog.Close()
			require.False(t, prog.Program.CompileDiagnostics().Incomplete())
			if reload {
				ssaapi.ProgramCache.Remove(name)
				defer ssaapi.ProgramCache.Remove(name)
				prog, err = ssaapi.FromDatabase(name)
				require.NoError(t, err)
				defer prog.Close()
				require.True(t, prog.IsFromDatabase())
			}
			res, err := prog.SyntaxFlowWithError(`observe(* as $copied)
inspectSecond(* as $other)
inspectFirst(* as $original)`)
			require.NoError(t, err)
			require.False(t, res.IsIncomplete())
			require.Empty(t, res.GetErrors())
			for label, want := range map[string]int{"copied": 7, "other": 11, "original": 19} {
				args := res.GetValues(label)
				require.Len(t, args, 1)
				number := args[0].GetConst()
				require.NotNil(t, number, "%s = %v", label, args[0])
				require.EqualValues(t, want, number.GetRawValue())
			}
		})
	}
}

func TestCSharpWideStructComposition(t *testing.T) {
	// Four levels of six fields exceed the normal member budget when
	// child methods are expanded into every parent's signature.
	var source strings.Builder
	source.WriteString(csharpCell)
	last := "Cell"
	var path string
	for d := 0; d < 4; d++ {
		typ := fmt.Sprintf("Container%d", d)
		var calls []string
		var writes []string
		fmt.Fprintf(&source, "public struct %s {", typ)
		for i := 0; i < 6; i++ {
			fmt.Fprintf(&source, "public %s F%d;", last, i)
			calls = append(calls, fmt.Sprintf("F%d.Read()", i))
			writes = append(writes, fmt.Sprintf("F%d.Fill();", i))
		}
		fmt.Fprintf(&source, "public int Read(){return %s;} public void Fill(){%s} }\n", strings.Join(calls, "+"), strings.Join(writes, ""))
		path += fmt.Sprintf(".F%d", d+1)
		last = typ
	}
	for _, c := range []struct {
		name, output, store string
		reverse, want       bool
	}{
		{"direct", "a.Read()", "", false, true},
		{"cleared", "a.Read()", "a.Fill();", false, false},
		{"reverse", "Forward(a)", "", true, true},
		{"reverse_cleared", "Forward(a)", "a.Fill();", true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			entry := fmt.Sprintf(`public class A {
   public static int origin(){return 3;}
   public static void observe(int n){}
   public static int Sum(%[1]s value){return value.Read();}
   public static int Forward(%[1]s input){return Sum(input);}
   public static void Main(){%[1]s a=new %[1]s();a%[2]s.First=origin();%[3]s observe(%[4]s);}
  }`, last, path, c.store, c.output)
			types := source.String()
			program := types + entry
			if c.reverse {
				lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(types, csharpCell)), "\n")
				program = entry
				for i := len(lines) - 1; i >= 0; i-- {
					program += "\n" + lines[i]
				}
				program += "\n" + csharpCell
			}
			flow.CheckQueries(t, ssaconfig.CSHARP, "App.cs", program, c.want, flow.Backward, flow.Forward)
		})
	}
}

func TestCSharpReceiverArgumentStorage(t *testing.T) {
	const types = `
public struct Sample {
 public int N, Data, Other;
 public Sample(int n){N=n;Data=0;Other=0;}
 public int Shown {get{return Data;} set{Data=value;}}
 public int Read(){return N+Data;}
 public int Inspect(){return Shown;}
 public void Fill(){N=6;N=8;}
 public void Change(){Shown=12;}
}
public struct Shelf {
 public Sample A, B;
 public int Read(){return A.Read()+B.Read();}
 public void Reset(){A.Fill();B.Fill();}
}`
	const body = `public class Entry {
 public static int origin(){return 4;}
 public static void observe(int x){}
 public static int Read(Shelf a){return a.Read();}
 public static Shelf Copy(Shelf s){s.Reset();return s;}
 public static void Clear(ref Shelf target){target.Reset();}
 public static Sample From(int x){return new Sample(x);}
 public static void Main(){Shelf s=new Shelf(); %s}
}`
	for _, c := range []struct {
		name, action string
		want         bool
	}{
		{"getter", "s.A.Data=origin();observe(s.A.Inspect());", true},
		{"getter_unrelated", "s.A.Other=origin();observe(s.A.Inspect());", false},
		{"setter", "s.A.Data=origin();s.A.Change();observe(s.A.Data);", false},
		{"initializer", "s.A=new Sample(origin());observe(s.Read());", true},
		{"initializer_overwrite", "s.A=new Sample(origin());s.Reset();observe(s.Read());", false},
		{"factory", "s.B=From(origin());observe(s.Read());", true},
		{"factory_overwrite", "s.B=From(origin());s.Reset();observe(s.B.N);", false},
		{"copy", "s.A.N=origin();Shelf result=Copy(s);observe(s.Read());", true},
		{"copy_changed", "s.A.N=origin();Shelf result=Copy(s);observe(result.Read());", false},
		{"ref", "s.A.N=origin();Clear(ref s);observe(s.Read());", false},
		{"ref_kept", "s.A.Data=origin();Clear(ref s);observe(s.Read());", true},
		{"inline_kept", "s.B.Data=origin();observe(Read(Copy(s)));", true},
		{"inline_changed", "s.B.N=origin();observe(Read(Copy(s)));", false},
		{"field_kept", "s.B.Data=origin();observe(Copy(s).B.Data);", true},
		{"field_changed", "s.B.N=origin();observe(Copy(s).B.N);", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			files := map[string]string{"Entry.cs": fmt.Sprintf(body, c.action), "Storage.cs": types}
			flow.CheckFiles(t, ssaconfig.CSHARP, files, c.want, flow.Backward, flow.Forward)
		})
	}
}
