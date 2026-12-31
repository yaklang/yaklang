package rust_test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestRustModuleFlow(t *testing.T) {
	// Force directory boundaries to exercise both the streaming and cyclic
	// cases rather than relying on the small-project batch optimization.
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MIN_FILES", "1")
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MIN_BYTES", "1")
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MAX_FILES", "1")
	t.Setenv("YAK_SSA_COMPILE_UNIT_BATCH_MIN_UNITS", "1")

	const data = `fn origin()->i32 {7} pub fn read()->i32 {origin()}`
	const clean = `pub fn read()->i32 {0}`
	for _, tc := range []struct {
		name, decl, body string
		files            map[string]string
		want             bool
	}{
		{"defined later", "mod z;", "observe(z::read());", map[string]string{"z.rs": data}, true},
		{"same name", "mod a;mod z;", "observe(z::read());", map[string]string{"a.rs": data, "z.rs": clean}, false},
		{"nested", "mod a;", "observe(crate::a::z::read());", map[string]string{"a.rs": "pub mod z;", "a/z/mod.rs": data}, true},
		{"inline", "mod a {pub mod z;}", "observe(self::a::z::read());", map[string]string{"a/z.rs": data}, true},
		{"parent", "mod z;mod a;", "observe(a::get());", map[string]string{"z.rs": data, "a/mod.rs": "pub fn get()->i32{super::z::read()}"}, true},
		{"group import", "mod a;mod z;use crate::{z::read as get,a::read as ignore};", "observe(get());", map[string]string{"a.rs": clean, "z.rs": data}, true},
		{"nested import", "mod z;mod a;use a::read as get;", "{use crate::z::read as get;let _=get();}observe(get());", map[string]string{"a.rs": clean, "z.rs": data}, false},
		{"local alias", "mod z;", "observe(item());use crate::z::read as item;", map[string]string{"z.rs": data}, true},
		{"local closure", "mod z;use z::read;", "let read=||0;observe(read());", map[string]string{"z.rs": data}, false},
		{"reexport", "mod z;mod view;", "observe(view::get());", map[string]string{"z.rs": data, "view/mod.rs": "pub use crate::z::read as get;"}, true},
		{"private import", "mod z;mod view;", "observe(view::get());", map[string]string{"z.rs": data, "view/mod.rs": "use crate::z::read as get;"}, false},
		{"unique glob", "mod z;use z::*;", "observe(read());", map[string]string{"z.rs": data}, true},
		{"ambiguous glob", "mod a;mod z;use a::*;use z::*;", "observe(read());", map[string]string{"a.rs": clean, "z.rs": data}, false},
		{"external path", `#[path="other.rs"] mod z;`, "observe(z::read());", map[string]string{"z.rs": clean, "other.rs": data}, true},
		{"no declaration", "", "observe(a::read());", map[string]string{"a.rs": data}, false},
		{"ambiguous file", "mod z;", "observe(z::read());", map[string]string{"z.rs": data, "z/mod.rs": clean}, false},
		{"restricted", "mod a;", "observe(a::z::read());", map[string]string{"a.rs": "pub mod z;", "a/z.rs": "fn origin()->i32{7} pub(super) fn read()->i32{origin()}"}, false},
		{"restricted to crate", "mod a;", "observe(a::z::read());", map[string]string{"a.rs": "pub mod z;", "a/z.rs": "fn origin()->i32{7} pub(crate) fn read()->i32{origin()}"}, true},
		{"separate tree", "mod a;", "observe(a::z::read());", map[string]string{"a.rs": "pub mod z;", "a/z.rs": clean, "other/main.rs": "mod a;fn main(){}", "other/a.rs": "pub mod z;", "other/a/z.rs": data}, false},
		{"private module", "mod a;", "observe(a::z::read());", map[string]string{"a.rs": "mod z;", "a/z.rs": data}, false},
		{"recursive aliases", "mod z;use a as b;use b as a;", "observe(a::read());", map[string]string{"z.rs": data}, false},
		{"separate roots", "mod z;", "observe(z::read());", map[string]string{"z.rs": clean, "other/lib.rs": "mod z;", "other/z.rs": data}, false},
		{"split cycle sibling a", "mod a;mod b;fn origin()->i32{7} pub fn root()->i32{origin()}", "let _=b::get();observe(a::get());", map[string]string{"a/mod.rs": "pub fn get()->i32{super::root()}", "b/mod.rs": "pub fn get()->i32{super::root()}"}, true},
		{"split cycle sibling b", "mod a;mod b;fn origin()->i32{7} pub fn root()->i32{origin()}", "let _=a::get();observe(b::get());", map[string]string{"a/mod.rs": "pub fn get()->i32{super::root()}", "b/mod.rs": "pub fn get()->i32{super::root()}"}, true},
		{"ambiguous file in split cycle", "mod z;mod a;", "let _=a::get();observe(z::read());", map[string]string{"a/mod.rs": "pub fn get()->i32{super::z::read()}", "z.rs": data, "z/mod.rs": clean}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.files["main.rs"] = tc.decl + "\nfn observe(_v:i32){}\nfn main(){" + tc.body + "}"
			flow.CheckFiles(t, ssaconfig.RUST, tc.files, tc.want, flow.Backward, flow.Forward)
		})
	}
}
