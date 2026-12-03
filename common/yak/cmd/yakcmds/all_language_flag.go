package yakcmds

import "strings"

// NormalizeAllLanguageFlag fills in the default kind when --all-language is
// used without a value.
//
// The flag takes an optional value, and flag parsing rejects a bare string flag
// with "flag needs an argument". Rewriting the bare form to
// --all-language=source keeps both "--all-language" and "--all-language all"
// valid, and keeps the flags after a bare form parseable: flag parsing stops at
// the first bare word, so a value left in place would swallow them.
func NormalizeAllLanguageFlag(args []string) []string {
	if !isCodeScanInvocation(args) {
		return args
	}
	out := make([]string, 0, len(args)+1)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg != "--all-language" && arg != "-all-language" {
			out = append(out, arg)
			continue
		}
		if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
			out = append(out, arg) // the value follows
			continue
		}
		out = append(out, arg+"=source")
	}
	return out
}

// isCodeScanInvocation reports whether the command line runs code-scan (or one
// of its aliases). Only that command defines --all-language, so every other
// invocation (including a script and its own arguments) is left untouched.
func isCodeScanInvocation(args []string) bool {
	for _, arg := range args {
		switch arg {
		case "code-scan", "codescan", "sfscan":
			return true
		}
	}
	return false
}
