package yakcmds

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/gadget"
	"github.com/yaklang/yaklang/common/urfavecli"
)

type ysoOutputOptions struct {
	out    io.Writer
	path   string
	format string
	base64 bool
}

func outputOptionsFromContext(c *cli.Context, out io.Writer) ysoOutputOptions {
	return ysoOutputOptions{
		out:    out,
		path:   c.String("output"),
		format: c.String("format"),
		base64: c.Bool("base64"),
	}
}

// emitYsoPayload applies the requested encoding and writes it either to the
// output file or to out. When -o is present no payload bytes go to stdout.
func emitYsoPayload(opts ysoOutputOptions, data []byte) error {
	payload, err := formatYsoPayload(data, opts.format, opts.base64)
	if err != nil {
		return err
	}
	return writeYsoOutput(opts, payload)
}

// emitYsoViewStatePayload handles ViewState output. ViewState wrappers already
// return a base64 text representation, so raw/base64 output must not encode it
// a second time; hex encodes the base64 text itself.
func emitYsoViewStatePayload(opts ysoOutputOptions, wrapped string) error {
	var payload []byte
	switch strings.ToLower(strings.TrimSpace(opts.format)) {
	case "hex":
		payload = []byte(hex.EncodeToString([]byte(wrapped)) + "\n")
	case "", "raw", "base64":
		payload = []byte(wrapped + "\n")
	default:
		return fmt.Errorf("unsupported output format %q (expected raw/base64/hex)", opts.format)
	}
	return writeYsoOutput(opts, payload)
}

func writeYsoOutput(opts ysoOutputOptions, payload []byte) error {
	if opts.path != "" {
		if err := os.WriteFile(opts.path, payload, 0o644); err != nil {
			return fmt.Errorf("write to file %s failed: %w", opts.path, err)
		}
		fmt.Fprintf(os.Stderr, "write to file: %s (%d bytes)\n", opts.path, len(payload))
		return nil
	}
	if opts.out == nil {
		opts.out = os.Stdout
	}
	_, err := opts.out.Write(payload)
	return err
}

func formatYsoPayload(data []byte, format string, asBase64 bool) ([]byte, error) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "hex":
		return []byte(hex.EncodeToString(data) + "\n"), nil
	case "base64":
		return []byte(base64.StdEncoding.EncodeToString(data) + "\n"), nil
	case "", "raw":
		if asBase64 {
			return []byte(base64.StdEncoding.EncodeToString(data) + "\n"), nil
		}
		return data, nil
	default:
		return nil, fmt.Errorf("unsupported output format %q (expected raw/base64/hex)", format)
	}
}

// findProvider resolves a Provider by Lang() or Aliases(). The first requested
// name is used in the error message to make missing registrations obvious.
func findProvider(providers []gadget.Provider, names ...string) (gadget.Provider, error) {
	for _, want := range names {
		wantNorm := gadget.NormalizeName(want)
		for _, p := range providers {
			if p == nil {
				continue
			}
			if gadget.NormalizeName(p.Lang()) == wantNorm {
				return p, nil
			}
			for _, alias := range p.Aliases() {
				if gadget.NormalizeName(alias) == wantNorm {
					return p, nil
				}
			}
		}
	}
	name := ""
	if len(names) > 0 {
		name = names[0]
	}
	return nil, fmt.Errorf("%s provider 未注册", name)
}

// lookupSpec asks the Provider first, then falls back to a forgiving
// NormalizeName match over List(). Providers remain the source of truth for
// aliases; this only makes CLI lookup tolerant of casing/separators.
func lookupSpec(p gadget.Provider, name string) (gadget.ChainSpec, bool) {
	if spec, ok := p.Get(name); ok {
		return spec, true
	}
	want := gadget.NormalizeName(name)
	for _, spec := range p.List() {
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

func resolveProviderName(c *cli.Context, flagName string) (string, []string) {
	args := c.Args()
	if name := c.String(flagName); name != "" {
		return name, []string(args)
	}
	return args.Get(0), args.Tail()
}

func newPHPYsoCommand(out io.Writer, providers []gadget.Provider) *cli.Command {
	return &cli.Command{
		Name:  "php",
		Usage: "生成 PHP 反序列化 payload",
		Flags: append(commonYsoOutputFlags(),
			cli.StringFlag{Name: "chain,c", Usage: "PHP 链名，如 LaravelRCE1"},
			cli.StringFlag{Name: "func,f", Usage: "回调函数名，如 system"},
			cli.StringFlag{Name: "param,p", Usage: "回调函数参数"},
			cli.StringFlag{Name: "cmd", Usage: "系统命令（命令执行链）"},
			cli.StringFlag{Name: "code", Usage: "PHP 代码/表达式（代码执行链）"},
			cli.StringFlag{Name: "remote-path", Usage: "远端文件路径（文件读写链）"},
			cli.StringFlag{Name: "data", Usage: "原始数据内容"},
			cli.Int64Flag{Name: "timestamp", Usage: "Unix 时间戳（0 表示使用当前时间）"},
		),
		Action: func(c *cli.Context) error {
			p, err := findProvider(providers, "php")
			if err != nil {
				return err
			}
			if c.Bool("list") {
				fmt.Fprint(out, gadget.FormatChainList(p))
				return nil
			}
			name, rest := resolveProviderName(c, "chain")
			if name == "" {
				return errors.New("php chain name is required")
			}
			spec, ok := lookupSpec(p, name)
			if !ok {
				return fmt.Errorf("php 不支持链: %s（使用 `yak yso php --list` 查看可用链）", name)
			}
			req, err := requestFromPositionals("php", spec, rest)
			if err != nil {
				return err
			}
			applyPHPFlags(c, req)
			return generateProviderPayload(out, p, spec.Name, req, outputOptionsFromContext(c, out))
		},
	}
}

func newPythonYsoCommand(out io.Writer, providers []gadget.Provider) *cli.Command {
	return &cli.Command{
		Name:    "python",
		Aliases: []string{"pickle"},
		Usage:   "生成 Python pickle 反序列化 payload（别名 pickle）",
		Flags: append(commonYsoOutputFlags(),
			cli.StringFlag{Name: "gadget,g", Usage: "Python gadget/预设名，如 CreateOSSystem"},
			cli.StringFlag{Name: "cmd", Usage: "系统命令（ossystem / ntsystem 链）"},
			cli.StringFlag{Name: "code", Usage: "Python 代码/表达式（exec/eval 链）"},
			cli.StringSliceFlag{Name: "arg", Usage: "调用参数，可重复指定（subprocess.popen / custom）"},
			cli.StringFlag{Name: "module", Usage: "自定义 pickle 调用的模块名"},
			cli.StringFlag{Name: "attr", Usage: "自定义 pickle 调用的属性/函数名"},
			cli.BoolFlag{Name: "disasm", Usage: "对生成结果进行 pickle 反汇编并输出"},
		),
		Action: func(c *cli.Context) error {
			p, err := findProvider(providers, "python", "pickle")
			if err != nil {
				return err
			}
			if c.Bool("list") {
				fmt.Fprint(out, gadget.FormatChainList(p))
				return nil
			}
			name, rest := resolveProviderName(c, "gadget")
			if name == "" {
				return errors.New("python gadget name is required")
			}
			spec, ok := lookupSpec(p, name)
			if !ok {
				return fmt.Errorf("python 不支持 gadget: %s（使用 `yak yso python --list` 查看可用 gadget）", name)
			}
			req, err := requestFromPositionals("python", spec, rest)
			if err != nil {
				return err
			}
			applyPythonFlags(c, req)
			data, err := generateProviderData(p, spec.Name, req)
			if err != nil {
				return err
			}
			if c.Bool("disasm") {
				return emitYsoDisassembly(out, c, p, data)
			}
			return emitYsoPayload(outputOptionsFromContext(c, out), data)
		},
	}
}

func newDotnetYsoCommand(out io.Writer, providers []gadget.Provider) *cli.Command {
	return &cli.Command{
		Name:  "dotnet",
		Usage: "生成 .NET 反序列化 payload（含 ASP.NET ViewState 包装）",
		Flags: append(commonYsoOutputFlags(),
			cli.StringFlag{Name: "gadget,g", Usage: ".NET gadget 名，如 CreateTypeConfuseDelegate"},
			cli.StringFlag{Name: "formatter,f", Usage: "序列化格式: BinaryFormatter / LOSFormatter / SOAPFormatter"},
			cli.StringFlag{Name: "program", Usage: "要执行的程序名"},
			cli.StringFlag{Name: "args", Usage: "程序参数"},
			cli.StringFlag{Name: "url", Usage: "远端 URL（ObjectRef / VeeamCryptoKeyInfo 等）"},
			cli.StringFlag{Name: "data", Usage: "内联原始数据（如 DataSetXMLDiffGram 内层 payload）"},
			cli.StringFlag{Name: "data-file", Usage: "从文件读取原始数据"},
			cli.StringFlag{Name: "dll-file", Usage: "DLL 文件路径（读取后作为 payload 数据）"},
			cli.StringFlag{Name: "validation-key", Usage: "ViewState 验证密钥（hex）"},
			cli.StringFlag{Name: "decryption-key", Usage: "ViewState 解密密钥（hex，非空时使用 Protect 模式）"},
			cli.StringFlag{Name: "validation-alg", Value: "sha256", Usage: "ViewState 验证算法: sha256 / sha1"},
			cli.StringFlag{Name: "encryption-alg", Value: "aes", Usage: "ViewState 加密算法: aes"},
			cli.StringFlag{Name: "generator", Usage: "ViewState __VIEWSTATEGENERATOR（8 位 hex）"},
			cli.StringFlag{Name: "web-path", Usage: "ViewState Protect 模式的目标 Web 路径，如 /default.aspx"},
		),
		Action: func(c *cli.Context) error {
			p, err := findProvider(providers, "dotnet")
			if err != nil {
				return err
			}
			if c.Bool("list") {
				fmt.Fprint(out, gadget.FormatChainList(p))
				return nil
			}
			name, rest := resolveProviderName(c, "gadget")
			if name == "" {
				return errors.New("dotnet gadget name is required")
			}
			spec, ok := lookupSpec(p, name)
			if !ok {
				return fmt.Errorf("dotnet 不支持 gadget: %s（使用 `yak yso dotnet --list` 查看可用 gadget）", name)
			}
			req, err := requestFromPositionals("dotnet", spec, rest)
			if err != nil {
				return err
			}
			if err := applyDotnetFlags(c, req); err != nil {
				return err
			}
			opts := outputOptionsFromContext(c, out)

			validationKey := c.String("validation-key")
			decryptionKey := c.String("decryption-key")
			if validationKey == "" && decryptionKey == "" {
				return generateProviderPayload(out, p, spec.Name, req, opts)
			}

			wrapper, ok := p.(gadget.ViewStateWrapper)
			if !ok {
				return fmt.Errorf("dotnet provider 不支持 ViewState 包装")
			}
			data, err := generateProviderData(p, spec.Name, req)
			if err != nil {
				return err
			}
			wrapped, err := wrapper.WrapViewState(&gadget.ViewStateRequest{
				Payload:       data,
				ValidationKey: validationKey,
				DecryptionKey: decryptionKey,
				ValidationAlg: c.String("validation-alg"),
				EncryptionAlg: c.String("encryption-alg"),
				Generator:     c.String("generator"),
				WebPath:       c.String("web-path"),
			})
			if err != nil {
				return fmt.Errorf("ViewState 包装失败: %w", err)
			}
			return emitYsoViewStatePayload(opts, wrapped)
		},
	}
}

func runProviderGeneration(out io.Writer, p gadget.Provider, name string, rest []string, opts ysoOutputOptions) error {
	spec, ok := lookupSpec(p, name)
	if !ok {
		return fmt.Errorf("%s 不支持: %s（使用 `--list` 查看可用项）", p.Lang(), name)
	}
	req, err := requestFromPositionals(p.Lang(), spec, rest)
	if err != nil {
		return err
	}
	return generateProviderPayload(out, p, spec.Name, req, opts)
}

func generateProviderPayload(out io.Writer, p gadget.Provider, name string, req *gadget.Request, opts ysoOutputOptions) error {
	data, err := generateProviderData(p, name, req)
	if err != nil {
		return err
	}
	return emitYsoPayload(opts, data)
}

func generateProviderData(p gadget.Provider, name string, req *gadget.Request) ([]byte, error) {
	data, err := p.Generate(name, req)
	if err != nil {
		return nil, fmt.Errorf("%s 生成 %s 失败: %w", p.Lang(), name, err)
	}
	return data, nil
}

func emitYsoDisassembly(out io.Writer, c *cli.Context, p gadget.Provider, data []byte) error {
	d, ok := p.(gadget.Disassembler)
	if !ok {
		return fmt.Errorf("%s provider 不支持反汇编", p.Lang())
	}
	ops, err := d.Disassemble(data)
	if err != nil {
		return fmt.Errorf("反汇编失败: %w", err)
	}
	text := strings.Join(ops, "\n")
	if text != "" {
		text += "\n"
	}
	if path := c.String("output"); path != "" {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			return fmt.Errorf("write to file %s failed: %w", path, err)
		}
		fmt.Fprintf(os.Stderr, "write to file: %s (%d bytes)\n", path, len(text))
		return nil
	}
	if out == nil {
		out = os.Stdout
	}
	_, err = out.Write([]byte(text))
	return err
}

func applyPHPFlags(c *cli.Context, req *gadget.Request) {
	if v := c.String("func"); v != "" {
		req.Func = v
	}
	if v := c.String("param"); v != "" {
		req.Param = v
	}
	if v := c.String("cmd"); v != "" {
		req.Cmd = v
	}
	if v := c.String("code"); v != "" {
		req.Code = v
	}
	if v := c.String("remote-path"); v != "" {
		req.RemotePath = v
	}
	if c.IsSet("data") {
		req.Data = []byte(c.String("data"))
	}
	if c.IsSet("timestamp") {
		req.Timestamp = c.Int64("timestamp")
	}
}

func applyPythonFlags(c *cli.Context, req *gadget.Request) {
	if v := c.String("cmd"); v != "" {
		req.Cmd = v
	}
	if v := c.String("code"); v != "" {
		req.Code = v
	}
	if v := c.String("module"); v != "" {
		req.Module = v
	}
	if v := c.String("attr"); v != "" {
		req.Attr = v
	}
	if c.IsSet("arg") {
		req.Args = append([]string{}, c.StringSlice("arg")...)
	}
}

func applyDotnetFlags(c *cli.Context, req *gadget.Request) error {
	if v := c.String("formatter"); v != "" {
		req.Formatter = v
	}
	if v := c.String("program"); v != "" {
		req.Program = v
	}
	if v := c.String("args"); v != "" {
		req.ProgramArg = v
	}
	if v := c.String("url"); v != "" {
		req.URL = v
	}
	if c.IsSet("data") {
		req.Data = []byte(c.String("data"))
	}
	if v := c.String("data-file"); v != "" {
		data, err := os.ReadFile(v)
		if err != nil {
			return fmt.Errorf("read data file %s failed: %w", v, err)
		}
		req.Data = data
	}
	if v := c.String("dll-file"); v != "" {
		data, err := os.ReadFile(v)
		if err != nil {
			return fmt.Errorf("read dll file %s failed: %w", v, err)
		}
		req.Data = data
	}
	return nil
}

func requestFromPositionals(lang string, spec gadget.ChainSpec, args []string) (*gadget.Request, error) {
	req := &gadget.Request{}
	for i, ps := range spec.Params {
		if i >= len(args) {
			break
		}
		if err := assignRequestParam(lang, req, ps.Name, args[i]); err != nil {
			return nil, fmt.Errorf("invalid positional argument %s: %w", ps.Name, err)
		}
	}
	if len(args) > len(spec.Params) {
		req.Args = append(req.Args, args[len(spec.Params):]...)
	}
	return req, nil
}

func assignRequestParam(lang string, req *gadget.Request, name, value string) error {
	n := gadget.NormalizeName(name)
	switch lang {
	case "php":
		switch {
		case n == "func" || n == "function" || n == "callback" || n == "call":
			req.Func = value
		case n == "param" || n == "parameter":
			req.Param = value
		case n == "cmd" || n == "command":
			req.Cmd = value
		case n == "code" || n == "expr" || n == "expression":
			req.Code = value
		case strings.Contains(n, "remote") || n == "path" || n == "filepath":
			req.RemotePath = value
		case n == "data" || n == "content" || n == "payload" || n == "file":
			req.Data = []byte(value)
		case n == "timestamp" || n == "time":
			return setTimestamp(req, value)
		case n == "url" || n == "uri":
			req.URL = value
		default:
			req.Args = append(req.Args, value)
		}
	case "python":
		switch {
		case n == "cmd" || n == "command":
			req.Cmd = value
		case n == "code" || n == "expr" || n == "expression":
			req.Code = value
		case n == "module" || n == "mod":
			req.Module = value
		case n == "attr" || n == "attribute" || n == "method" || n == "func" || n == "function":
			req.Attr = value
		case n == "param" || n == "parameter":
			req.Param = value
		case n == "timestamp" || n == "time":
			return setTimestamp(req, value)
		default:
			req.Args = append(req.Args, value)
		}
	case "dotnet":
		switch {
		case n == "program" || n == "exe" || n == "process":
			req.Program = value
		case n == "arg" || n == "args" || n == "arguments" || n == "programarg":
			if req.ProgramArg == "" {
				req.ProgramArg = value
			} else {
				req.Args = append(req.Args, value)
			}
		case n == "cmd" || n == "command":
			req.Cmd = value
		case n == "code" || n == "expr" || n == "expression":
			req.Code = value
		case n == "url" || n == "uri":
			req.URL = value
		case n == "dll" || n == "dllfile" || n == "file" || n == "data" || n == "payload":
			req.Data = []byte(value)
		case n == "formatter" || n == "format":
			req.Formatter = value
		case n == "timestamp" || n == "time":
			return setTimestamp(req, value)
		default:
			req.Args = append(req.Args, value)
		}
	default:
		req.Args = append(req.Args, value)
	}
	return nil
}

func setTimestamp(req *gadget.Request, value string) error {
	ts, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil {
		return fmt.Errorf("invalid timestamp %q: %w", value, err)
	}
	req.Timestamp = ts
	return nil
}
