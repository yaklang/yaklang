// Package dispatch 统一暴露各类反序列化载荷生成器的「链名 -> 生成函数」映射，
// 供 CLI（yak yso）、开发工具（scripts/dev/yso-dev）以及后续的 gRPC 接口复用。
//
// 这样做的目的：避免在 yakcmds 与开发工具里各写一份反射调用逻辑。
package dispatch

import (
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/gadget/dotnet"
	"github.com/yaklang/yaklang/common/gadget/php"
	"github.com/yaklang/yaklang/common/gadget/pickle"
	"github.com/yaklang/yaklang/common/yso"
)

// Exports 汇总非 Java 的生成器命名空间。
// python 与 pickle 指向同一套实现：python 是语言维度的正式名，
// pickle 作为格式维度的兼容别名保留。
var Exports = map[string]map[string]interface{}{
	"php":    php.Exports,
	"python": pickle.Exports,
	"pickle": pickle.Exports,
	"dotnet": dotnet.Exports,
}

// Langs 返回支持的 payload 语言（java 在最前）。
func Langs() []string {
	names := make([]string, 0, len(Exports)+1)
	names = append(names, "java")
	for name := range Exports {
		names = append(names, name)
	}
	sort.Strings(names[1:])
	return names
}

// Count 返回某语言可用的链/函数数量（java 为 gadget 数）。
func Count(lang string) int {
	if lang == "" || lang == "java" {
		if yso.YsoConfigInstance == nil {
			return 0
		}
		return len(yso.YsoConfigInstance.Gadgets)
	}
	if exports, ok := Exports[lang]; ok {
		return len(exports)
	}
	return 0
}

// Call 用字符串参数调用某语言的生成函数。
// 支持 string / int / bool / []byte 形参，返回 ([]byte|string) 或 (T, bool)。
func Call(lang, name string, args []string) ([]byte, error) {
	exports, ok := Exports[lang]
	if !ok {
		return nil, fmt.Errorf("不支持的 lang: %s（可选 %s）", lang, strings.Join(Langs(), " / "))
	}
	fn, ok := exports[name]
	if !ok {
		return nil, fmt.Errorf("%s 中不存在链: %s", lang, name)
	}
	return callByStrings(fn, args)
}

// GenerateJava 生成 Java 序列化 payload（gadget + 链函数 + k:v 参数）。
func GenerateJava(gadget, chain string, params map[string]string) ([]byte, error) {
	obj, err := yso.GenerateGadget(gadget, chain, params)
	if err != nil {
		return nil, err
	}
	return yso.ToBytes(obj)
}

func callByStrings(fn interface{}, args []string) ([]byte, error) {
	v := reflect.ValueOf(fn)
	if v.Kind() != reflect.Func {
		return nil, fmt.Errorf("not a function")
	}
	t := v.Type()
	if t.NumIn() != len(args) {
		return nil, fmt.Errorf("需要 %d 个参数，实际 %d：%s", t.NumIn(), len(args), signature(t))
	}
	in := make([]reflect.Value, t.NumIn())
	for i := 0; i < t.NumIn(); i++ {
		raw := args[i]
		switch t.In(i).Kind() {
		case reflect.String:
			in[i] = reflect.ValueOf(raw).Convert(t.In(i))
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("参数 %d 需要整数: %w", i, err)
			}
			in[i] = reflect.ValueOf(n).Convert(t.In(i))
		case reflect.Bool:
			ok, err := strconv.ParseBool(raw)
			if err != nil {
				return nil, fmt.Errorf("参数 %d 需要布尔值: %w", i, err)
			}
			in[i] = reflect.ValueOf(ok)
		case reflect.Slice:
			if t.In(i).Elem().Kind() != reflect.Uint8 {
				return nil, fmt.Errorf("参数 %d 暂不支持 %s", i, t.In(i))
			}
			in[i] = reflect.ValueOf([]byte(raw)).Convert(t.In(i))
		default:
			return nil, fmt.Errorf("参数 %d 暂不支持 %s", i, t.In(i))
		}
	}

	outs := v.Call(in)
	var data []byte
	ok := true
	for _, o := range outs {
		switch o.Kind() {
		case reflect.Slice:
			if o.Type().Elem().Kind() == reflect.Uint8 {
				data = append([]byte{}, o.Bytes()...)
			}
		case reflect.String:
			data = []byte(o.String())
		case reflect.Bool:
			ok = ok && o.Bool()
		}
	}
	if !ok {
		return nil, fmt.Errorf("生成失败（函数返回 false）")
	}
	if data == nil {
		return nil, fmt.Errorf("函数没有返回字节或字符串")
	}
	return data, nil
}

func signature(t reflect.Type) string {
	params := make([]string, 0, t.NumIn())
	for i := 0; i < t.NumIn(); i++ {
		params = append(params, t.In(i).String())
	}
	return "(" + strings.Join(params, ", ") + ")"
}

// List 返回某语言支持的全部链/函数及签名的可读文本。
func List(lang string) (string, error) {
	if lang == "" || lang == "java" {
		return listJava(), nil
	}
	exports, ok := Exports[lang]
	if !ok {
		return "", fmt.Errorf("不支持的 lang: %s（可选 %s）", lang, strings.Join(Langs(), " / "))
	}
	var b strings.Builder
	names := sortedKeys(exports)
	fmt.Fprintf(&b, "%s: %d 个可用链/函数\n", lang, len(names))
	for _, name := range names {
		fn := exports[name]
		t := reflect.TypeOf(fn)
		if t == nil || t.Kind() != reflect.Func {
			fmt.Fprintf(&b, "  %-32s = %v\n", name, fn)
			continue
		}
		rets := make([]string, 0, t.NumOut())
		for i := 0; i < t.NumOut(); i++ {
			rets = append(rets, t.Out(i).String())
		}
		fmt.Fprintf(&b, "  %-32s %s -> (%s)\n", name, signature(t), strings.Join(rets, ", "))
	}
	return b.String(), nil
}

func listJava() string {
	cfg := yso.YsoConfigInstance
	if cfg == nil {
		return "yso config 未加载\n"
	}
	var b strings.Builder

	gadgetNames := make([]string, 0, len(cfg.Gadgets))
	for name := range cfg.Gadgets {
		gadgetNames = append(gadgetNames, string(name))
	}
	sort.Strings(gadgetNames)
	fmt.Fprintf(&b, "java: %d 个 gadget\n", len(gadgetNames))
	for _, name := range gadgetNames {
		g := cfg.Gadgets[yso.GadgetType(name)]
		kind := "transform"
		if g.IsTemplateImpl {
			kind = "template"
		}
		fmt.Fprintf(&b, "  %-30s [%s] %s\n", name, kind, g.Desc)
	}

	chainNames := make([]string, 0, len(cfg.ReflectChainFunction))
	for name := range cfg.ReflectChainFunction {
		chainNames = append(chainNames, name)
	}
	sort.Strings(chainNames)
	fmt.Fprintf(&b, "\n链函数 (%d)：\n", len(chainNames))
	for _, name := range chainNames {
		params := make([]string, 0, len(cfg.ReflectChainFunction[name].Args))
		for _, p := range cfg.ReflectChainFunction[name].Args {
			params = append(params, string(p.Name))
		}
		fmt.Fprintf(&b, "  %-30s 参数: %s\n", name, strings.Join(params, ", "))
	}

	classNames := make([]string, 0, len(cfg.Classes))
	for name := range cfg.Classes {
		classNames = append(classNames, string(name))
	}
	sort.Strings(classNames)
	fmt.Fprintf(&b, "\n利用类 (%d)：%s\n", len(classNames), strings.Join(classNames, ", "))
	return b.String()
}

func sortedKeys(m map[string]interface{}) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
