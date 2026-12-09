package yakcmds

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/yaklang/yaklang/common/gadget"
	"github.com/yaklang/yaklang/common/gadget/dotnet"
	"github.com/yaklang/yaklang/common/gadget/php"
	"github.com/yaklang/yaklang/common/gadget/pickle"
	"github.com/yaklang/yaklang/common/urfavecli"
	"github.com/yaklang/yaklang/common/yso"
)

var YsoCommands = []*cli.Command{}

func init() {
	YsoCommands = append(YsoCommands, createYsoCommand())
}

// createYsoCommand is the production entrypoint for `yak yso`. It wires the
// concrete PHP, Python/pickle and .NET providers into the injectable command.
// Java support does not depend on the Provider contract and is handled directly.
func createYsoCommand() *cli.Command {
	return newYsoCommand(os.Stdout,
		php.NewProvider(),
		pickle.NewProvider(),
		dotnet.NewProvider(),
	)
}

// newYsoCommand builds a fully-injectable `yak yso` command. All payload bytes
// are written to out (defaults to os.Stdout); progress and error messages go to
// os.Stderr. Providers are matched by Lang()/Aliases(), so tests can inject
// lightweight mocks without importing any concrete language package.
func newYsoCommand(out io.Writer, providers ...gadget.Provider) *cli.Command {
	if out == nil {
		out = os.Stdout
	}
	return &cli.Command{
		Name:      "yso",
		HelpName:  "yak-yso",
		Usage:     "生成 Java / PHP / Python / .NET 反序列化 payload",
		UsageText: ysoRootUsageText(),
		Flags: append(commonYsoOutputFlags(),
			cli.StringFlag{
				Name:   "lang,l",
				Usage:  "（已废弃，建议使用子命令）payload 语言: java/php/python/pickle/dotnet",
				Hidden: true,
			},
		),
		Subcommands: []cli.Command{
			*newJavaYsoCommand(out),
			*newPHPYsoCommand(out, providers),
			*newPythonYsoCommand(out, providers),
			*newDotnetYsoCommand(out, providers),
		},
		Action: func(c *cli.Context) error {
			return runYsoRoot(c, out, providers)
		},
	}
}

func ysoRootUsageText() string {
	return `子命令:
  yak yso java   <Gadget> <链函数> "<参数k:v,...>"   生成 Java payload
  yak yso php    <链名> [参数...]                   生成 PHP payload
  yak yso python <gadget> [参数...]                 生成 Python pickle payload（别名 pickle）
  yak yso dotnet <gadget> [参数...]                 生成 .NET payload

公共选项（各子命令均支持）:
  -o, --output <file>     输出 payload 到文件；默认写 stdout
  -b, --base64            等价于 --format base64
      --format <fmt>      raw（默认）/ base64 / hex；优先级 hex > base64 > raw
      --list              列出当前语言的链/函数及参数签名

旧版 Java 调用方式仍然兼容（建议把 flag 放在位置参数之前）:
  yak yso -b CommonsCollections6 raw_cmd "cmd:whoami"
  yak yso -o payload.bin CommonsCollections2 SpringEcho "cmd:whoami,position:header"

示例:
  yak yso java -b CommonsCollections6 raw_cmd "cmd:whoami"
  yak yso php --chain LaravelRCE1 --func system --param id -b
  yak yso python --gadget CreateOSSystem --cmd id --format hex
  yak yso dotnet --gadget CreateTypeConfuseDelegate --program cmd --args "/c calc" --formatter BinaryFormatter
  yak yso php --list
`
}

func commonYsoOutputFlags() []cli.Flag {
	return []cli.Flag{
		cli.StringFlag{
			Name:  "output,o",
			Usage: "输出 payload 到指定文件（不向 stdout 写 payload）",
		},
		cli.BoolFlag{
			Name:  "base64,b",
			Usage: "以 base64 编码输出 payload（等价于 --format base64）",
		},
		cli.StringFlag{
			Name:  "format",
			Value: "raw",
			Usage: "输出格式: raw / base64 / hex",
		},
		cli.BoolFlag{
			Name:  "list",
			Usage: "列出该语言支持的链/函数及参数签名",
		},
	}
}

func newJavaYsoCommand(out io.Writer) *cli.Command {
	return &cli.Command{
		Name:  "java",
		Usage: "生成 Java 反序列化 payload（兼容旧版 `yak yso <Gadget> <链> <参数>`）",
		Flags: append(commonYsoOutputFlags(),
			cli.StringFlag{Name: "gadget,g", Usage: "Java gadget 名称，如 CommonsCollections6"},
			cli.StringFlag{Name: "chain", Usage: "链函数名称，如 raw_cmd / win_cmd / loadjar"},
			cli.StringFlag{Name: "params", Usage: "k:v,k:v 形式的链函数参数"},
		),
		Action: func(c *cli.Context) error {
			if c.Bool("list") {
				return listJavaGadgets(out)
			}
			args := c.Args()
			gadgetName := c.String("gadget")
			idx := 0
			if gadgetName == "" {
				gadgetName = args.Get(0)
				idx = 1
			}
			chain := c.String("chain")
			if chain == "" {
				chain = args.Get(idx)
				idx++
			}
			params := c.String("params")
			if params == "" {
				params = args.Get(idx)
			}
			if gadgetName == "" {
				return errors.New("gadget name is required")
			}
			return runJavaGeneration(out, gadgetName, chain, params, outputOptionsFromContext(c, out))
		},
	}
}

func runYsoRoot(c *cli.Context, out io.Writer, providers []gadget.Provider) error {
	lang := c.String("lang")
	if c.Bool("list") {
		if lang == "" || strings.EqualFold(lang, "java") {
			return listJavaGadgets(out)
		}
		p, err := findProvider(providers, lang)
		if err != nil {
			return err
		}
		fmt.Fprint(out, gadget.FormatChainList(p))
		return nil
	}

	args := c.Args()
	if len(args) == 0 {
		printYsoOverview(out, providers)
		return nil
	}

	if lang != "" && !strings.EqualFold(lang, "java") {
		p, err := findProvider(providers, lang)
		if err != nil {
			return err
		}
		name := args.Get(0)
		if name == "" {
			return fmt.Errorf("%s chain name is required", p.Lang())
		}
		return runProviderGeneration(out, p, name, args.Tail(), outputOptionsFromContext(c, out))
	}

	return runJavaGeneration(out, args.Get(0), args.Get(1), args.Get(2), outputOptionsFromContext(c, out))
}

func printYsoOverview(out io.Writer, providers []gadget.Provider) {
	fmt.Fprint(out, `yak yso — 反序列化载荷生成

用法:
  yak yso java   <Gadget> <链函数> "<参数k:v,...>"
  yak yso php    <链名> [参数...]
  yak yso python <gadget> [参数...]                  （别名: pickle）
  yak yso dotnet <gadget> [参数...]
  yak yso <Gadget> <链函数> "<参数k:v,...>"          兼容旧版 Java 用法
  yak yso --list                                     列出 Java 全部链与签名
  yak yso <语言> --list                              列出该语言全部链与签名

公共输出选项: -o/--output <file>、-b/--base64、--format raw|base64|hex

`)
	fmt.Fprintf(out, "Provider 状态: %s\n\n", providerSummary(providers))
	if err := listJavaGadgets(out); err != nil {
		fmt.Fprintf(os.Stderr, "list java gadgets failed: %v\n", err)
	}
}

func providerSummary(providers []gadget.Provider) string {
	if len(providers) == 0 {
		return "无（仅内置 Java；未注册 PHP / Python / .NET Provider）"
	}
	items := make([]string, 0, len(providers))
	for _, p := range providers {
		if p == nil {
			continue
		}
		items = append(items, fmt.Sprintf("%s(%d)", p.Lang(), len(p.List())))
	}
	sort.Strings(items)
	return strings.Join(items, ", ")
}

func listJavaGadgets(out io.Writer) error {
	cfg := yso.YsoConfigInstance
	if cfg == nil {
		return errors.New("yso config 未加载")
	}

	gadgetNames := make([]string, 0, len(cfg.Gadgets))
	for name := range cfg.Gadgets {
		gadgetNames = append(gadgetNames, string(name))
	}
	sort.Strings(gadgetNames)
	fmt.Fprintf(out, "java: %d 个 gadget\n", len(gadgetNames))
	for _, name := range gadgetNames {
		g := cfg.Gadgets[yso.GadgetType(name)]
		kind := "transform"
		if g.IsTemplateImpl {
			kind = "template"
		}
		fmt.Fprintf(out, "  %-30s [%s] %s\n", name, kind, g.Desc)
	}

	chainNames := make([]string, 0, len(cfg.ReflectChainFunction))
	for name := range cfg.ReflectChainFunction {
		chainNames = append(chainNames, name)
	}
	sort.Strings(chainNames)
	fmt.Fprintf(out, "\n链函数 (%d)：\n", len(chainNames))
	for _, name := range chainNames {
		params := make([]string, 0, len(cfg.ReflectChainFunction[name].Args))
		for _, p := range cfg.ReflectChainFunction[name].Args {
			params = append(params, string(p.Name))
		}
		fmt.Fprintf(out, "  %-30s 参数: %s\n", name, strings.Join(params, ", "))
	}

	classNames := make([]string, 0, len(cfg.Classes))
	for name := range cfg.Classes {
		classNames = append(classNames, string(name))
	}
	sort.Strings(classNames)
	fmt.Fprintf(out, "\n利用类 (%d)：%s\n", len(classNames), strings.Join(classNames, ", "))
	return nil
}

func runJavaGeneration(out io.Writer, gadgetName, chain, rawParams string, opts ysoOutputOptions) error {
	if gadgetName == "" {
		return errors.New("gadget name is required")
	}
	if yso.YsoConfigInstance == nil {
		return errors.New("yso config 未加载")
	}
	cfg, ok := yso.YsoConfigInstance.Gadgets[yso.GadgetType(gadgetName)]
	if !ok {
		return fmt.Errorf("not support gadget: %s", gadgetName)
	}

	var gadgetIns *yso.JavaObject
	if cfg.IsTemplateImpl {
		if chain == "" {
			return fmt.Errorf("class type is required for template gadget %s", gadgetName)
		}
		params, err := parseKVParams(rawParams)
		if err != nil {
			return err
		}
		genOpts := []yso.GenClassOptionFun{yso.SetClassType(yso.ClassType(chain))}
		for k, v := range params {
			genOpts = append(genOpts, yso.SetClassParam(k, v))
		}
		classIns, err := yso.GenerateClass(genOpts...)
		if err != nil {
			return fmt.Errorf("generate class failed: %w", err)
		}
		classBytes, err := yso.ToBytes(classIns)
		if err != nil {
			return fmt.Errorf("generate class bytes failed: %w", err)
		}
		gadgetIns, err = yso.GenerateGadget(gadgetName, yso.SetClassBytes(classBytes))
		if err != nil {
			return fmt.Errorf("generate gadget failed: %w", err)
		}
	} else {
		if chain == "" {
			return fmt.Errorf("chain function is required for gadget %s", gadgetName)
		}
		if rawParams == "" {
			return errors.New("params is required")
		}
		params, err := parseKVParams(rawParams)
		if err != nil {
			return err
		}
		gadgetIns, err = yso.GenerateGadget(gadgetName, chain, params)
		if err != nil {
			return fmt.Errorf("generate gadget failed: %w", err)
		}
	}

	bs, err := yso.ToBytes(gadgetIns)
	if err != nil {
		return fmt.Errorf("generate bytes failed: %w", err)
	}
	return emitYsoPayload(opts, bs)
}

// parseKVParams parses `k:v,k:v` pairs. SplitN keeps values that contain
// colons (for example `url:http://host/path`) intact.
func parseKVParams(raw string) (map[string]string, error) {
	params := make(map[string]string)
	if strings.TrimSpace(raw) == "" {
		return params, nil
	}
	for _, item := range strings.Split(raw, ",") {
		if item == "" {
			continue
		}
		kv := strings.SplitN(item, ":", 2)
		if len(kv) != 2 || kv[0] == "" {
			return nil, fmt.Errorf("invalid param %q: expected key:value", item)
		}
		params[kv[0]] = kv[1]
	}
	return params, nil
}
