package ssaapi_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
	"github.com/yaklang/yaklang/common/yak/ssaapi/test/flow"
)

func TestCompileLanguageAlias(t *testing.T) {
	for _, tc := range []struct {
		input, frontend ssaconfig.Language
		source          string
	}{
		{"go", ssaconfig.GO, "package main\nfunc main() {}"},
		{"GoLang", ssaconfig.GO, "package main\nfunc main() {}"},
		{"js", ssaconfig.TS, "const value = 1;"},
		{"ts", ssaconfig.TS, "const value: number = 1;"},
		{"c++", ssaconfig.CPP, "int main() { return 0; }"},
		{"py", ssaconfig.PYTHON, "value = 1\n"},
		{"objc", ssaconfig.OBJC, "@interface Demo : NSObject\n@end\n@implementation Demo\n@end\n"},
		{"objective-c", ssaconfig.OBJC, "int main() { return 0; }"},
		{"swift", ssaconfig.SWIFT, "let value = 1\nprintln(value)\n"},
		{"swiftlang", ssaconfig.SWIFT, "let value = 1\nprintln(value)\n"},
		{"perl", ssaconfig.PERL, "my $value = 1;\n"},
		{"pl", ssaconfig.PERL, "my $value = 1;\n"},
		{"erlang", ssaconfig.ERLANG, "-module(demo).\nvalue() -> 1.\n"},
		{"erl", ssaconfig.ERLANG, "-module(demo).\nvalue() -> 1.\n"},
		{"ruby", ssaconfig.RUBY, "value = 1\n"},
		{"rb", ssaconfig.RUBY, "value = 1\n"},
		{"r", ssaconfig.R, "value <- 1\n"},
		{"rlang", ssaconfig.R, "value <- 1\n"},
		{"fortran", ssaconfig.FORTRAN, "program main\ninteger :: value\nvalue = 1\nend program main\n"},
		{"f90", ssaconfig.FORTRAN, "program main\ninteger :: value\nvalue = 1\nend program main\n"},
		{"f95", ssaconfig.FORTRAN, "program main\ninteger :: value\nvalue = 1\nend program main\n"},
		{"for", ssaconfig.FORTRAN, "program main\ninteger :: value\nvalue = 1\nend program main\n"},
	} {
		t.Run(string(tc.input), func(t *testing.T) {
			flow.WithProgram(t, tc.input, func(t *testing.T, opts ...ssaconfig.Option) (*ssaapi.Program, error) {
				return ssaapi.Parse(tc.source, opts...)
			}, func(t *testing.T, p *ssaapi.Program) {
				require.Equal(t, tc.frontend, p.GetLanguage())
			})
		})
	}
}
