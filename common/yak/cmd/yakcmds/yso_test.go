package yakcmds

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yaklang/yaklang/common/gadget"
	cli "github.com/yaklang/yaklang/common/urfavecli"
)

type ysoMockProvider struct {
	lang        string
	aliases     []string
	specs       []gadget.ChainSpec
	generate    func(name string, req *gadget.Request) ([]byte, error)
	disassemble func(data []byte) ([]string, error)
	wrap        func(req *gadget.ViewStateRequest) (string, error)
	lastReq     *gadget.Request
	lastVSReq   *gadget.ViewStateRequest
}

func (m *ysoMockProvider) Lang() string      { return m.lang }
func (m *ysoMockProvider) Aliases() []string { return m.aliases }
func (m *ysoMockProvider) List() []gadget.ChainSpec {
	return m.specs
}

func (m *ysoMockProvider) Get(name string) (gadget.ChainSpec, bool) {
	want := gadget.NormalizeName(name)
	for _, spec := range m.specs {
		if gadget.NormalizeName(spec.Name) == want {
			return spec, true
		}
		for _, alias := range spec.Aliases {
			if gadget.NormalizeName(alias) == want {
				return spec, true
			}
		}
	}
	return gadget.ChainSpec{}, false
}

func (m *ysoMockProvider) Generate(name string, req *gadget.Request) ([]byte, error) {
	m.lastReq = req
	if m.generate != nil {
		return m.generate(name, req)
	}
	return []byte("payload:" + name), nil
}

func (m *ysoMockProvider) Disassemble(data []byte) ([]string, error) {
	if m.disassemble == nil {
		return nil, errors.New("disassembler not configured")
	}
	return m.disassemble(data)
}

func (m *ysoMockProvider) WrapViewState(req *gadget.ViewStateRequest) (string, error) {
	m.lastVSReq = req
	if m.wrap == nil {
		return "", errors.New("viewstate wrapper not configured")
	}
	return m.wrap(req)
}

func newPHPTestProvider() *ysoMockProvider {
	return &ysoMockProvider{
		lang: "php",
		specs: []gadget.ChainSpec{
			{
				Name:   "LaravelRCE1",
				Family: "Laravel",
				Params: []gadget.ParamSpec{
					{Name: "func", Required: true},
					{Name: "param", Required: true},
				},
			},
			{
				Name:   "MonologFW1",
				Family: "Monolog",
				Params: []gadget.ParamSpec{
					{Name: "func"},
					{Name: "param"},
					{Name: "timestamp"},
				},
			},
		},
	}
}

func newPythonTestProvider() *ysoMockProvider {
	return &ysoMockProvider{
		lang:    "python",
		aliases: []string{"pickle"},
		specs: []gadget.ChainSpec{
			{
				Name:   "CreateOSSystem",
				Family: "OS",
				Params: []gadget.ParamSpec{{Name: "cmd", Required: true}},
			},
			{
				Name:   "Custom",
				Family: "Custom",
				Params: []gadget.ParamSpec{
					{Name: "module"},
					{Name: "attr"},
					{Name: "args", Kind: gadget.ParamStrings},
				},
			},
		},
	}
}

func newDotnetTestProvider() *ysoMockProvider {
	return &ysoMockProvider{
		lang: "dotnet",
		specs: []gadget.ChainSpec{
			{
				Name: "CreateTypeConfuseDelegate",
				Params: []gadget.ParamSpec{
					{Name: "program"},
					{Name: "args"},
				},
				Formatters: []string{"BinaryFormatter", "LOSFormatter"},
			},
		},
	}
}

func runYsoTestCommand(t *testing.T, providers []gadget.Provider, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	var appOut bytes.Buffer
	app := cli.NewApp()
	app.Name = "yak"
	app.Writer = &appOut
	app.ErrWriter = &appOut
	app.Commands = []cli.Command{*newYsoCommand(&out, providers...)}
	err := app.Run(append([]string{"yak", "yso"}, args...))
	if err != nil {
		t.Logf("app output: %s", appOut.String())
	}
	return out.String(), err
}

func TestYsoPHPFlags(t *testing.T) {
	p := newPHPTestProvider()
	out, err := runYsoTestCommand(t, []gadget.Provider{p},
		"php", "--chain", "LaravelRCE1", "--func", "system", "--param", "id")
	if err != nil {
		t.Fatalf("php flags failed: %v", err)
	}
	if out != "payload:LaravelRCE1" {
		t.Fatalf("unexpected output %q", out)
	}
	if p.lastReq == nil || p.lastReq.Func != "system" || p.lastReq.Param != "id" {
		t.Fatalf("flags not mapped to request: %+v", p.lastReq)
	}
}

func TestYsoPHPPositionalFallbackAndAliases(t *testing.T) {
	p := newPHPTestProvider()
	out, err := runYsoTestCommand(t, []gadget.Provider{p},
		"php", "LaravelRCE1", "system", "id")
	if err != nil {
		t.Fatalf("php positional failed: %v", err)
	}
	if out != "payload:LaravelRCE1" {
		t.Fatalf("unexpected output %q", out)
	}
	if p.lastReq == nil || p.lastReq.Func != "system" || p.lastReq.Param != "id" {
		t.Fatalf("positional args not mapped to request: %+v", p.lastReq)
	}

	p = newPHPTestProvider()
	_, err = runYsoTestCommand(t, []gadget.Provider{p},
		"php", "-c", "LaravelRCE1", "-f", "system", "-p", "id")
	if err != nil {
		t.Fatalf("php short flags failed: %v", err)
	}
	if p.lastReq == nil || p.lastReq.Func != "system" || p.lastReq.Param != "id" {
		t.Fatalf("short flags not mapped to request: %+v", p.lastReq)
	}
}

func TestYsoPHPRemainingFlags(t *testing.T) {
	p := newPHPTestProvider()
	_, err := runYsoTestCommand(t, []gadget.Provider{p},
		"php", "--chain", "MonologFW1", "--func", "system", "--param", "id",
		"--cmd", "whoami", "--code", "echo 1;", "--remote-path", "/tmp/x",
		"--data", "raw-data", "--timestamp", "1700000000")
	if err != nil {
		t.Fatalf("php flags failed: %v", err)
	}
	req := p.lastReq
	if req == nil {
		t.Fatal("provider was not called")
	}
	if req.Cmd != "whoami" || req.Code != "echo 1;" || req.RemotePath != "/tmp/x" ||
		string(req.Data) != "raw-data" || req.Timestamp != 1700000000 {
		t.Fatalf("php flags not mapped: %+v", req)
	}
}

func TestYsoPythonFlagsAndAlias(t *testing.T) {
	p := newPythonTestProvider()
	out, err := runYsoTestCommand(t, []gadget.Provider{p},
		"python", "--gadget", "CreateOSSystem", "--cmd", "id")
	if err != nil {
		t.Fatalf("python flags failed: %v", err)
	}
	if out != "payload:CreateOSSystem" {
		t.Fatalf("unexpected output %q", out)
	}
	if p.lastReq == nil || p.lastReq.Cmd != "id" {
		t.Fatalf("python cmd not mapped: %+v", p.lastReq)
	}

	p = newPythonTestProvider()
	_, err = runYsoTestCommand(t, []gadget.Provider{p}, "pickle", "CreateOSSystem", "id")
	if err != nil {
		t.Fatalf("pickle alias/positional failed: %v", err)
	}
	if p.lastReq == nil || p.lastReq.Cmd != "id" {
		t.Fatalf("pickle positional cmd not mapped: %+v", p.lastReq)
	}
}

func TestYsoPythonCustomArgsAndDisasm(t *testing.T) {
	p := newPythonTestProvider()
	_, err := runYsoTestCommand(t, []gadget.Provider{p},
		"python", "--gadget", "Custom", "--module", "os", "--attr", "system",
		"--arg", "id", "--arg", "whoami")
	if err != nil {
		t.Fatalf("python custom failed: %v", err)
	}
	req := p.lastReq
	if req == nil || req.Module != "os" || req.Attr != "system" {
		t.Fatalf("python custom fields not mapped: %+v", req)
	}
	if strings.Join(req.Args, ",") != "id,whoami" {
		t.Fatalf("python --arg not collected: %+v", req.Args)
	}

	p = newPythonTestProvider()
	p.disassemble = func(data []byte) ([]string, error) {
		return []string{"PUSH", "STOP"}, nil
	}
	out, err := runYsoTestCommand(t, []gadget.Provider{p},
		"python", "--gadget", "CreateOSSystem", "--cmd", "id", "--disasm")
	if err != nil {
		t.Fatalf("python disasm failed: %v", err)
	}
	if out != "PUSH\nSTOP\n" {
		t.Fatalf("unexpected disasm output %q", out)
	}
}

func TestYsoDotnetFlagsAndViewState(t *testing.T) {
	p := newDotnetTestProvider()
	out, err := runYsoTestCommand(t, []gadget.Provider{p},
		"dotnet", "--gadget", "CreateTypeConfuseDelegate", "--program", "cmd",
		"--args", "/c calc", "--formatter", "BinaryFormatter")
	if err != nil {
		t.Fatalf("dotnet flags failed: %v", err)
	}
	if out != "payload:CreateTypeConfuseDelegate" {
		t.Fatalf("unexpected output %q", out)
	}
	req := p.lastReq
	if req == nil || req.Program != "cmd" || req.ProgramArg != "/c calc" || req.Formatter != "BinaryFormatter" {
		t.Fatalf("dotnet flags not mapped: %+v", req)
	}

	p = newDotnetTestProvider()
	p.wrap = func(req *gadget.ViewStateRequest) (string, error) {
		if string(req.Payload) != "payload:CreateTypeConfuseDelegate" {
			t.Fatalf("unexpected viewstate payload %q", req.Payload)
		}
		return "wrapped-viewstate", nil
	}
	out, err = runYsoTestCommand(t, []gadget.Provider{p},
		"dotnet", "--gadget", "CreateTypeConfuseDelegate", "--program", "cmd",
		"--validation-key", "aabb", "--decryption-key", "ccdd",
		"--validation-alg", "sha1", "--encryption-alg", "aes",
		"--generator", "12345678", "--web-path", "/default.aspx")
	if err != nil {
		t.Fatalf("dotnet viewstate failed: %v", err)
	}
	if out != "wrapped-viewstate\n" {
		t.Fatalf("unexpected viewstate output %q", out)
	}
	if p.lastVSReq == nil || p.lastVSReq.ValidationKey != "aabb" || p.lastVSReq.DecryptionKey != "ccdd" ||
		p.lastVSReq.ValidationAlg != "sha1" || p.lastVSReq.Generator != "12345678" ||
		p.lastVSReq.WebPath != "/default.aspx" {
		t.Fatalf("viewstate fields not mapped: %+v", p.lastVSReq)
	}
}

func TestYsoDotnetDLLFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "payload.dll")
	if err := os.WriteFile(path, []byte("MZ-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := newDotnetTestProvider()
	_, err := runYsoTestCommand(t, []gadget.Provider{p},
		"dotnet", "--gadget", "CreateTypeConfuseDelegate", "--dll-file", path)
	if err != nil {
		t.Fatalf("dotnet dll-file failed: %v", err)
	}
	if p.lastReq == nil || string(p.lastReq.Data) != "MZ-bytes" {
		t.Fatalf("dll file not loaded: %+v", p.lastReq)
	}
}

func TestYsoList(t *testing.T) {
	out, err := runYsoTestCommand(t, []gadget.Provider{newPHPTestProvider()}, "php", "--list")
	if err != nil {
		t.Fatalf("php --list failed: %v", err)
	}
	for _, want := range []string{"php: 2 gadgets", "[Laravel]", "LaravelRCE1", "MonologFW1"} {
		if !strings.Contains(out, want) {
			t.Fatalf("php --list missing %q:\n%s", want, out)
		}
	}

	out, err = runYsoTestCommand(t, []gadget.Provider{newPythonTestProvider()}, "pickle", "--list")
	if err != nil {
		t.Fatalf("pickle --list failed: %v", err)
	}
	if !strings.Contains(out, "CreateOSSystem") {
		t.Fatalf("pickle --list missing gadget:\n%s", out)
	}

	out, err = runYsoTestCommand(t, nil, "--list")
	if err != nil {
		t.Fatalf("root --list failed: %v", err)
	}
	for _, want := range []string{"java:", "CommonsCollections1", "链函数"} {
		if !strings.Contains(out, want) {
			t.Fatalf("root --list missing %q:\n%s", want, out)
		}
	}
}

func TestYsoRootOverview(t *testing.T) {
	out, err := runYsoTestCommand(t, []gadget.Provider{newPHPTestProvider()})
	if err != nil {
		t.Fatalf("root overview failed: %v", err)
	}
	for _, want := range []string{"yak yso", "yak yso java", "Provider 状态: php(2)", "java:"} {
		if !strings.Contains(out, want) {
			t.Fatalf("overview missing %q:\n%s", want, out)
		}
	}
}

func TestYsoFormats(t *testing.T) {
	provider := func() *ysoMockProvider {
		p := newPHPTestProvider()
		p.generate = func(name string, req *gadget.Request) ([]byte, error) {
			return []byte("abc"), nil
		}
		return p
	}
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"php", "--chain", "LaravelRCE1", "--cmd", "id"}, "abc"},
		{[]string{"php", "--chain", "LaravelRCE1", "--cmd", "id", "--format", "raw"}, "abc"},
		{[]string{"php", "--chain", "LaravelRCE1", "--cmd", "id", "--format", "base64"}, "YWJj\n"},
		{[]string{"php", "--chain", "LaravelRCE1", "--cmd", "id", "-b"}, "YWJj\n"},
		{[]string{"php", "--chain", "LaravelRCE1", "--cmd", "id", "--format", "hex"}, "616263\n"},
		{[]string{"php", "--chain", "LaravelRCE1", "--cmd", "id", "--format", "hex", "-b"}, "616263\n"},
		// Flags after positional args must still work on subcommands.
		{[]string{"php", "LaravelRCE1", "system", "id", "-b"}, "YWJj\n"},
	}
	for _, tc := range cases {
		out, err := runYsoTestCommand(t, []gadget.Provider{provider()}, tc.args...)
		if err != nil {
			t.Fatalf("%v: %v", tc.args, err)
		}
		if out != tc.want {
			t.Fatalf("%v: got %q want %q", tc.args, out, tc.want)
		}
	}
}

func TestYsoOutputFile(t *testing.T) {
	provider := func() *ysoMockProvider {
		p := newPHPTestProvider()
		p.generate = func(name string, req *gadget.Request) ([]byte, error) {
			return []byte("abc"), nil
		}
		return p
	}
	path := filepath.Join(t.TempDir(), "payload.bin")
	out, err := runYsoTestCommand(t, []gadget.Provider{provider()},
		"php", "--chain", "LaravelRCE1", "--cmd", "id", "-o", path)
	if err != nil {
		t.Fatalf("-o failed: %v", err)
	}
	if out != "" {
		t.Fatalf("-o must not write payload to stdout, got %q", out)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "abc" {
		t.Fatalf("unexpected file content %q", raw)
	}

	path = filepath.Join(t.TempDir(), "payload.txt")
	out, err = runYsoTestCommand(t, []gadget.Provider{provider()},
		"php", "--chain", "LaravelRCE1", "--cmd", "id", "--format", "base64", "-o", path)
	if err != nil {
		t.Fatalf("-o --format base64 failed: %v", err)
	}
	if out != "" {
		t.Fatalf("-o must not write payload to stdout, got %q", out)
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "YWJj\n" {
		t.Fatalf("unexpected encoded file content %q", raw)
	}
}

func TestYsoErrors(t *testing.T) {
	t.Run("unknown php chain", func(t *testing.T) {
		_, err := runYsoTestCommand(t, []gadget.Provider{newPHPTestProvider()},
			"php", "--chain", "NoSuchChain", "--cmd", "id")
		if err == nil || !strings.Contains(err.Error(), "不支持链") {
			t.Fatalf("expected unknown chain error, got %v", err)
		}
	})
	t.Run("missing chain name", func(t *testing.T) {
		_, err := runYsoTestCommand(t, []gadget.Provider{newPHPTestProvider()}, "php", "--cmd", "id")
		if err == nil || !strings.Contains(err.Error(), "chain name is required") {
			t.Fatalf("expected missing chain error, got %v", err)
		}
	})
	t.Run("provider not registered", func(t *testing.T) {
		for _, lang := range []string{"php", "python", "dotnet"} {
			_, err := runYsoTestCommand(t, nil, lang, "--list")
			if err == nil || !strings.Contains(err.Error(), lang+" provider 未注册") {
				t.Fatalf("%s: expected provider-not-registered error, got %v", lang, err)
			}
		}
	})
	t.Run("provider generation error", func(t *testing.T) {
		p := newPHPTestProvider()
		p.generate = func(name string, req *gadget.Request) ([]byte, error) {
			if req.Cmd == "" {
				return nil, errors.New("cmd is required")
			}
			return []byte("ok"), nil
		}
		_, err := runYsoTestCommand(t, []gadget.Provider{p}, "php", "--chain", "LaravelRCE1")
		if err == nil || !strings.Contains(err.Error(), "cmd is required") {
			t.Fatalf("expected generation error, got %v", err)
		}
	})
	t.Run("unsupported format", func(t *testing.T) {
		_, err := runYsoTestCommand(t, []gadget.Provider{newPHPTestProvider()},
			"php", "--chain", "LaravelRCE1", "--cmd", "id", "--format", "nope")
		if err == nil || !strings.Contains(err.Error(), "unsupported output format") {
			t.Fatalf("expected format error, got %v", err)
		}
	})
	t.Run("unknown java gadget subcommand", func(t *testing.T) {
		_, err := runYsoTestCommand(t, nil, "java", "NoSuchGadget", "raw_cmd", "cmd:id")
		if err == nil || !strings.Contains(err.Error(), "not support gadget") {
			t.Fatalf("expected unknown gadget error, got %v", err)
		}
	})
	t.Run("legacy java positional route", func(t *testing.T) {
		_, err := runYsoTestCommand(t, nil, "-b", "NoSuchGadget", "raw_cmd", "cmd:id")
		if err == nil || !strings.Contains(err.Error(), "not support gadget: NoSuchGadget") {
			t.Fatalf("expected legacy route error, got %v", err)
		}
	})
	t.Run("java missing gadget", func(t *testing.T) {
		_, err := runYsoTestCommand(t, nil, "java")
		if err == nil || !strings.Contains(err.Error(), "gadget name is required") {
			t.Fatalf("expected missing gadget error, got %v", err)
		}
	})
}
