// yso-dev 是反序列化载荷生成器的轻量开发工具。
//
// 与 yak 引擎的区别：它只依赖 common/yso 与 common/gadget/*，不链接 gRPC / 数据库 /
// 插件系统，因此编译只需几秒、产物几 MB，适合改链/改模板时快速验证。
//
// 用法：
//
//	yso-dev list [-lang java|php|python|pickle|dotnet]
//	yso-dev gen -lang php -name LaravelRCE1 -o out.bin system id
//	yso-dev gen -lang java -name CommonsCollections6 -chain raw_cmd -params "cmd:whoami" -b
package main

import (
	"encoding/base64"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/yaklang/yaklang/common/gadget/dispatch"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "list":
		fs := flag.NewFlagSet("list", flag.ExitOnError)
		lang := fs.String("lang", "java", "语言: java/php/python/pickle/dotnet")
		_ = fs.Parse(os.Args[2:])
		text, err := dispatch.List(*lang)
		if err != nil {
			fatal(err)
		}
		fmt.Print(text)
	case "gen":
		gen(os.Args[2:])
	case "-h", "--help", "help":
		usage()
	default:
		usage()
	}
}

func gen(argv []string) {
	fs := flag.NewFlagSet("gen", flag.ExitOnError)
	lang := fs.String("lang", "java", "语言: java/php/python/pickle/dotnet")
	name := fs.String("name", "", "gadget/链名")
	chain := fs.String("chain", "raw_cmd", "Java 链函数（raw_cmd/win_cmd/bcel/...）")
	params := fs.String("params", "", "Java 参数，形如 cmd:whoami,position:header")
	out := fs.String("o", "", "输出到文件（默认 stdout）")
	asB64 := fs.Bool("b", false, "输出 base64")

	// Go 的 flag 遇到第一个位置参数就停止解析，这里把 flag 提前，
	// 让 `gen -lang php -name X system id -o out` 这种写法也成立。
	_ = fs.Parse(reorderFlags(argv))

	if *name == "" {
		fatal(fmt.Errorf("必须指定 -name"))
	}

	var (
		data []byte
		err  error
	)
	if *lang == "java" {
		p := map[string]string{}
		for _, item := range strings.Split(*params, ",") {
			if item == "" {
				continue
			}
			kv := strings.SplitN(item, ":", 2)
			if len(kv) != 2 {
				fatal(fmt.Errorf("参数格式应为 k:v，收到 %q", item))
			}
			p[kv[0]] = kv[1]
		}
		data, err = dispatch.GenerateJava(*name, *chain, p)
	} else {
		data, err = dispatch.Call(*lang, *name, fs.Args())
	}
	if err != nil {
		fatal(err)
	}

	if *out != "" {
		if err := os.WriteFile(*out, data, 0o644); err != nil {
			fatal(err)
		}
		fmt.Printf("write to file: %s (%d bytes)\n", *out, len(data))
		return
	}
	if *asB64 {
		fmt.Println(base64.StdEncoding.EncodeToString(data))
		return
	}
	os.Stdout.Write(data)
}

// reorderFlags 把 -flag 及其取值提到前面，位置参数保持原顺序。
func reorderFlags(argv []string) []string {
	valueFlags := map[string]bool{
		"-lang": true, "--lang": true,
		"-name": true, "--name": true,
		"-chain": true, "--chain": true,
		"-params": true, "--params": true,
		"-o": true, "--o": true,
	}
	var flags, rest []string
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			if valueFlags[a] && i+1 < len(argv) {
				i++
				flags = append(flags, argv[i])
			}
			continue
		}
		rest = append(rest, a)
	}
	return append(flags, rest...)
}

func usage() {
	fmt.Fprintln(os.Stderr, `yso-dev — 反序列化载荷生成器开发工具

  yso-dev list [-lang java|php|python|pickle|dotnet]
  yso-dev gen -lang <语言> -name <链名> [参数...] [-o file] [-b]
  yso-dev gen -lang java -name <Gadget> -chain raw_cmd -params "cmd:whoami"

示例:
  yso-dev list -lang php
  yso-dev gen -lang php -name LaravelRCE1 system id -o /tmp/x.bin
  yso-dev gen -lang python -name CreateOSSystem id -b
  yso-dev gen -lang java -name GWT -chain raw_cmd -params "cmd:whoami" -b`)
	os.Exit(2)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
