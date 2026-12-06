package tests

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
)

func TestJavaOverloadUsesPrimitiveParserReturnType(t *testing.T) {
	prog, err := ssaapi.Parse(`class Example {
    static String choose(String value) { return value; }
    static String choose(int value) { return "fixed"; }
    void use() {
        String input = source();
        implicitSink(choose(Integer.parseInt(input)));
        qualifiedSink(choose(java.lang.Integer.parseInt(input)));
        explicitSink(choose(input));
        customSink(choose(Custom.Integer.parseInt(input)));
    }
}
class Custom {
    static class Integer {
        static String parseInt(String value) { return value; }
    }
}`, ssaapi.WithLanguage("java"))
	require.NoError(t, err)
	res, err := prog.SyntaxFlowWithError(`
source() as $source
implicitSink(* #{until: "* & $source"}-> as $implicit)
qualifiedSink(* #{until: "* & $source"}-> as $qualified)
explicitSink(* #{until: "* & $source"}-> as $explicit)
customSink(* #{until: "* & $source"}-> as $custom)
`)
	require.NoError(t, err)
	require.Empty(t, res.GetValues("implicit"))
	require.Empty(t, res.GetValues("qualified"))
	require.Len(t, res.GetValues("explicit"), 1)
	require.Len(t, res.GetValues("custom"), 1)
}

func TestJavaAssignmentInTry(t *testing.T) {
	prog, err := ssaapi.Parse(`class Copier {
		void copy(String input) {
			String path = null;
			java.io.FileOutputStream output = null;
			try {
				path = "dir/" + input;
				output = new java.io.FileOutputStream(path, false);
			} finally {
				if (output != null) output.close();
			}
		}
	}`, ssaapi.WithLanguage("java"))
	require.NoError(t, err)
	result, err := prog.SyntaxFlowWithError(`
	copy<getFormalParams> as $params
	/^java\.io\.FileOutputStream$/() as $ctors
	$ctors<getActualParams><slice(index=1)> #{until: "* & $params"}-> as $flow
	`)
	require.NoError(t, err)
	require.NotEmpty(t, result.GetValues("ctors"))
	require.NotEmpty(t, result.GetValues("flow"))
}

func TestJavaMapWriteAfterArgumentEvaluation(t *testing.T) {
	prog, err := ssaapi.Parse(`class Cache {
		void test() {
			java.util.HashMap<String, String> cache = new java.util.HashMap<>();
			cache.put("payload", produce());
			cache.put("other", "fixed");
			consume(cache.get("payload"));
		}
	}`, ssaapi.WithLanguage("java"))
	require.NoError(t, err)
	res, err := prog.SyntaxFlowWithError(`
	produce() as $source
	consume(* as $args)
	`)
	require.NoError(t, err)
	require.Len(t, res.GetValues("source"), 1)
	require.Len(t, res.GetValues("args"), 1)
	require.Equal(t, res.GetValues("source")[0].GetId(), res.GetValues("args")[0].GetId())
}

func TestJavaRefinedNullCheck(t *testing.T) {
	CheckAllJavaPrintlnValue(`class Records {
		void test(String key, String other) {
			if (key == null) key = "fallback";
			if (key != null) println(1); else println(2);
			if (other == null) other = maybeNull();
			if (other == null) println(3); else println(4);
		}
	}`, []string{"1", "3", "4"}, t)
}

func TestJavaNormalReturnNullness(t *testing.T) {
	prog, err := ssaapi.Parse(`class Choices {
		void paths(String data, Decoder decoder) {
			if (new Choices() == null) unreachable();
			String text = java.net.URLDecoder.decode(data, "UTF-8");
			if (text == null) unreachable();
			if (java.util.Objects.requireNonNull(data) == null) unreachable();
			if (decoder.decode(data, "UTF-8") == null) missing(); else present();
		}
	}`, ssaapi.WithLanguage("java"))
	require.NoError(t, err)
	res, err := prog.SyntaxFlowWithError(`
	unreachable() as $dead
	missing() as $missing
	present() as $present
	`)
	require.NoError(t, err)
	require.Empty(t, res.GetValues("dead"))
	require.Len(t, res.GetValues("missing"), 1)
	require.Len(t, res.GetValues("present"), 1)
}

func TestJavaStringContentFolding(t *testing.T) {
	CheckJavaPrintlnValue(`
		String label = "a😀bc";
		println(label.length());
		println(label.indexOf("bc"));
		println(label.substring(1, 3));
		println(label.substring(3).startsWith("b"));
		println(label.endsWith("bc"));
		println(label.substring(5).isEmpty());
		println(label.equals("other"));
		switch (label.indexOf("bc")) {
		case 3: println(9); break;
		default: println(10);
		}
	`, []string{"5", "3", `"😀"`, "true", "true", "true", "false", "9"}, t)
}

func TestJavaLocalCollectionUpdates(t *testing.T) {
	CheckJavaPrintlnValue(`
		java.util.ArrayList<String> list = new java.util.ArrayList<>();
		list.add("tail");
		list.add(0, "head");
		String old = list.set(1, "next");
		String head = list.remove(0);
		String next = list.get(0);
		java.util.HashMap<String,String> map = new java.util.HashMap<>();
		map.put("k", next);
		String previous = map.remove("k");
		println(old); println(head); println(previous);
	`, []string{`"tail"`, `"head"`, `"next"`}, t)
}

func TestJavaCollectionFactsAfterUnknownMutation(t *testing.T) {
	prog, err := ssaapi.Parse(`class Cache {
		void test() {
			java.util.HashMap<String,String> map = new java.util.HashMap<>();
			map.put("k", "first");
			change(map);
			observe(map.get("k"));
			map.put("k", "next");
			written(map.get("k"));
			java.util.ArrayList<String> list = new java.util.ArrayList<>();
			list.add("first");
			Integer boxed = 0;
			deleted(list.remove(boxed));
		}
	}`, ssaapi.WithLanguage("java"))
	require.NoError(t, err)
	res, err := prog.SyntaxFlowWithError(`
	observe(* as $unknown)
	written(* as $known)
	deleted(* as $removed)
	`)
	require.NoError(t, err)
	require.Len(t, res.GetValues("known"), 1)
	require.Equal(t, `"next"`, res.GetValues("known")[0].String())
	for _, name := range []string{"unknown", "removed"} {
		require.Len(t, res.GetValues(name), 1)
		require.False(t, res.GetValues(name)[0].IsConstInst(), name)
	}
}

func TestJavaStringFoldRequiresRepresentableResult(t *testing.T) {
	prog, err := ssaapi.Parse(`class Text {
		void test() {
			consume("a😀b".substring(1, 2));
			consume("abc".substring(3, 1));
		}
	}`, ssaapi.WithLanguage("java"))
	require.NoError(t, err)
	res, err := prog.SyntaxFlowWithError(`consume(* as $parts)`)
	require.NoError(t, err)
	require.Len(t, res.GetValues("parts"), 2)
	for _, part := range res.GetValues("parts") {
		require.False(t, part.IsConstInst())
	}
}

func TestJavaSwitchExpressionMergesLiveResults(t *testing.T) {
	prog, err := ssaapi.Parse(`class Router {
		String select(boolean flag) {
			return switch (readIndex()) {
				case 4 -> primary();
				case 6 -> {
					if (flag) yield fallback();
					yield secondary();
				}
				default -> missing();
			};
		}
		void test() { consume(select(true)); }
	}`, ssaapi.WithLanguage("java"))
	require.NoError(t, err)
	res, err := prog.SyntaxFlowWithError(`
	readIndex() as $selector
	/^(primary|fallback|secondary|missing)$/() as $alternatives
	consume(* #{until: "* & $alternatives"}-> as $reachable)
	`)
	require.NoError(t, err)
	require.Len(t, res.GetValues("selector"), 1)
	require.Len(t, res.GetValues("alternatives"), 4)
	require.Len(t, res.GetValues("reachable"), 4)
}

func TestJavaLambdaInvocation(t *testing.T) {
	prog, err := ssaapi.Parse(`import java.util.function.Function;
	class Mapper {
		void run() {
			Function<String,String> map = v -> convert(v);
			Function<String,String> alias = map;
			consume(alias.apply(produce()));
		}
	}`, ssaapi.WithLanguage("java"))
	require.NoError(t, err)
	res, err := prog.SyntaxFlowWithError(`
	produce() as $source
	convert() as $converted
	consume(* #{until: "* & $converted"}-> as $returned)
	convert(* #{until: "* & $source"}-> as $input)
	`)
	require.NoError(t, err)
	require.Len(t, res.GetValues("returned"), 1)
	require.Len(t, res.GetValues("input"), 1)
}

func TestJavaArrayDimensions(t *testing.T) {
	prog, err := ssaapi.Parse(`class Grid {
		void test() {
			int[][] cells = new int[3][dimension()];
			int[] widths = {3, 5};
			store(cells[2].length);
			count(widths.length);
			cells[2][0] = 7;
			slot(cells[2][0]);
			int[][] sparse = new int[2][];
			empty(sparse[0]);
		}
	}`, ssaapi.WithLanguage("java"))
	require.NoError(t, err)
	res, err := prog.SyntaxFlowWithError(`
	dimension() as $size
	store(* as $length)
	count(* as $count)
	slot(* as $slot)
	empty(* as $empty)
	`)
	require.NoError(t, err)
	require.Len(t, res.GetValues("size"), 1)
	require.Len(t, res.GetValues("length"), 1)
	require.Equal(t, res.GetValues("size")[0].GetId(), res.GetValues("length")[0].GetId())
	for name, want := range map[string]string{"count": "2", "slot": "7", "empty": "nil"} {
		require.Len(t, res.GetValues(name), 1)
		require.Equal(t, want, res.GetValues(name)[0].String())
	}
}

func TestJavaLargeArrayAvoidsSlotExplosion(t *testing.T) {
	prog, err := ssaapi.Parse(`class Buffer {
		void test() {
			byte[] buf = new byte[1000];
			report(buf.length);
		}
	}`, ssaapi.WithLanguage("java"))
	require.NoError(t, err)
	res, err := prog.SyntaxFlowWithError(`
	report(* as $length)
	*?{opcode: const && == 0} as $zeros
	`)
	require.NoError(t, err)
	require.Len(t, res.GetValues("length"), 1)
	require.Equal(t, "1000", res.GetValues("length")[0].String())
	require.Less(t, len(res.GetValues("zeros")), 32)
}
