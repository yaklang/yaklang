package pickle

// CreateOSSystem builds a pickle that runs os.system(cmd) on unpickle.
// Uses "posix" as CPython does on POSIX hosts. Use CreateNTSystem for
// Windows. Returns ok=false if cmd cannot be encoded as a BINUNICODE
// string.
func CreateOSSystem(cmd string) ([]byte, bool) {
	arg, ok := Str(cmd)
	if !ok {
		return nil, false
	}

	return Dump(Call("posix", "system", arg)), true
}

// CreateNTSystem is the Windows-equivalent of CreateOSSystem.
func CreateNTSystem(cmd string) ([]byte, bool) {
	arg, ok := Str(cmd)
	if !ok {
		return nil, false
	}

	return Dump(Call("nt", "system", arg)), true
}

// CreateExec builds a pickle that runs builtins.exec(code).
func CreateExec(code string) ([]byte, bool) {
	arg, ok := Str(code)
	if !ok {
		return nil, false
	}

	return Dump(Call("builtins", "exec", arg)), true
}

// CreateEval builds a pickle that runs builtins.eval(expr). For
// statements use CreateExec.
func CreateEval(expr string) ([]byte, bool) {
	arg, ok := Str(expr)
	if !ok {
		return nil, false
	}

	return Dump(Call("builtins", "eval", arg)), true
}

// CreateSubprocessPopen builds a pickle that calls subprocess.Popen(argv)
// with argv as a Python list of strings. Returns ok=false if any arg
// cannot be encoded as a BINUNICODE string.
func CreateSubprocessPopen(argv []string) ([]byte, bool) {
	frags := make([]Fragment, len(argv))
	for i, s := range argv {
		f, ok := Str(s)
		if !ok {
			return nil, false
		}
		frags[i] = f
	}

	return Dump(Call("subprocess", "Popen", ListOf(frags...))), true
}
