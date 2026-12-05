package yakcmds

import (
	"encoding/base64"
	"fmt"
	"os"

	"github.com/yaklang/yaklang/common/gadget/dispatch"
)

// printYsoOverview 打印总体说明 + Java 链列表。
// 在 `yak yso` 不带参数、或只给了 --lang 却没给链名时调用。
func printYsoOverview() {
	fmt.Fprint(os.Stdout, `yak yso — 反序列化载荷生成

用法:
  yak yso -b <Gadget> <链> "<参数k:v>"      生成 Java payload（-b base64 / -o 文件）
  yak yso --lang php    <链>   <参数...>    生成 PHP payload
  yak yso --lang python <函数> <参数...>    生成 Python pickle payload
  yak yso --lang dotnet <函数> <参数...>    生成 .NET payload
  yak yso --list                            列出 Java 全部链与签名
  yak yso --lang php --list                 列出某语言全部链与签名

示例:
  yak yso -b CommonsCollections6 raw_cmd "cmd:whoami"
  yak yso -b CommonsCollections2 SpringEcho "cmd:whoami,position:header"
  yak yso --lang php LaravelRCE1 system id -b
  yak yso --lang python CreateOSSystem id -b
  yak yso --lang dotnet CreateTypeConfuseDelegate cmd "/c calc" BinaryFormatter -b

`)
	fmt.Fprintf(os.Stdout, "语言概览: java %d / php %d / python %d / dotnet %d（各语言完整列表用 --list）\n\n",
		dispatch.Count("java"), dispatch.Count("php"), dispatch.Count("python"), dispatch.Count("dotnet"))
	if err := listLangGadgets("java"); err != nil {
		fmt.Fprintln(os.Stdout, err)
	}
}

// listLangGadgets 列出某语言支持的全部链/函数及参数签名（含 java）。
func listLangGadgets(lang string) error {
	text, err := dispatch.List(lang)
	if err != nil {
		return err
	}
	fmt.Fprint(os.Stdout, text)
	return nil
}

func listJavaGadgets() {
	if err := listLangGadgets("java"); err != nil {
		fmt.Fprintln(os.Stdout, err)
	}
}

// runLangGadget 执行 `yak yso --lang <php|python|pickle|dotnet> <链名> [参数...]`。
func runLangGadget(lang, name string, args []string, outputPath string, asBase64 bool) error {
	data, err := dispatch.Call(lang, name, args)
	if err != nil {
		return err
	}
	if outputPath != "" {
		if err := os.WriteFile(outputPath, data, 0o644); err != nil {
			return err
		}
		fmt.Fprintf(os.Stdout, "write to file: %s (%d bytes)\n", outputPath, len(data))
		return nil
	}
	if asBase64 {
		fmt.Fprintln(os.Stdout, base64.StdEncoding.EncodeToString(data))
		return nil
	}
	_, err = os.Stdout.Write(data)
	return err
}
