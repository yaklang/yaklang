package reifytools

import (
	"math"

	"github.com/yaklang/yaklang/common/ai/aid/aitool"
	"github.com/yaklang/yaklang/common/log"
)

// CreateReifyTools builds the four general-purpose binary reverse-engineering
// tools backed by common/yak/binary/service. The tools are grouped by workflow:
// inspect (read-only metadata), analyze (disassembly / lifting / decompilation),
// search (strings, constants, xrefs, data extraction), and project (persistent
// analysis store).
func CreateReifyTools() []*aitool.Tool {
	factory := aitool.NewFactory()
	register := func(name string, opts ...aitool.ToolOption) {
		if err := factory.RegisterTool(name, opts...); err != nil {
			log.Errorf("register %s tool: %v", name, err)
		}
	}
	registerWithTarget := func(name string, timeoutSeconds int, opts ...aitool.ToolOption) {
		opts = append(opts, targetSchemaOptions(timeoutSeconds)...)
		register(name, opts...)
	}

	registerWithTarget("reify_inspect", 60,
		aitool.WithVerboseName("Reify Binary Inspect"),
		aitool.WithVerboseNameZh("二进制侦察与元数据检查"),
		aitool.WithDescription("识别并检查原生二进制（ELF/PE/Mach-O/COFF/ar/MZ/WASM/裸固件）、.NET 程序集、Java 字节码（.class/.jar/.war/MR-JAR/.jmod/.apk/.dex）的格式、架构、语言、入口、节表、符号、函数边界、导入、重定位、动态依赖、debuglink 与一致性自检。只读不执行目标。"),
		aitool.WithKeywords([]string{
			"reify", "binary", "elf", "pe", "macho", "coff", "wasm", "firmware",
			"dotnet", "java", "jar", "apk", "dex", "reverse", "inspect", "symbols",
			"functions", "sections", "imports", "entry", "二进制", "逆向", "反编译",
			"入口", "符号表", "函数列表",
		}),
		aitool.WithCallback(makeInspectHandler()),
		strParam("path", "目标文件或目录绝对路径", "", true),
		strParam("view", "检查视图: detect|entry|sections|symbols|functions|imports|relocs|dynamic|debuglink|verify",
			"detect", false, "detect", "entry", "sections", "symbols", "functions", "imports", "relocs", "dynamic", "debuglink", "verify"),
		strParam("detail", "详细级别: summary 裁剪列表与正文，body 保留正文删索引，full 全部保留",
			"summary", false, "summary", "body", "full"),
		strParam("filter", "functions 名称/地址过滤，或 sections 节名过滤", "", false),
		intParam("limit", "列表上限", 100, 1, 2000),
		intParam("offset", "分页偏移", 0, 0, -1),
		boolParam("exec_only", "view=sections 时只保留可执行节", false),
		boolParam("program_headers", "view=sections 时附带 ELF program headers", false),
		strParam("symbol_include", "view=symbols 来源过滤", "", false, "", "all", "dynamic", "local", "imported"),
		strParam("symbol_kind", "view=symbols 类型过滤", "", false, "", "function", "object", "unknown"),
		strParam("debug_file", "外部调试文件路径或 auto（symbols/entry/verify）", "", false),
		boolParam("with_plt", "view=imports 时关联 PLT stub", false),
		boolParam("reachability", "view=dynamic 时计算导入调用可达性", false),
		boolParam("check_boundary", "view=functions 时输出 boundary_issues[]", false),
		strParam("address", "functions/verify/sections 指定地址", "", false),
	)

	registerWithTarget("reify_analyze", 120,
		aitool.WithVerboseName("Reify Binary Analyze"),
		aitool.WithVerboseNameZh("二进制反汇编与反编译分析"),
		aitool.WithDescription("对二进制按需执行反汇编（disasm）、伪 C/C#/Java 反编译（source/java）、多层 IR 提升（lift）、结构体恢复（structs）、单地址综合解释（explain）、调用图遍历（calls）、伪代码与指令追踪（trace）及 DWARF 行号查询（addr2line）。建议先用 reify_inspect 定位函数或类再聚焦调用。"),
		aitool.WithKeywords([]string{
			"reify", "disasm", "decompile", "source", "lift", "structs", "calls",
			"callgraph", "explain", "addr2line", "trace", "java", "dotnet", "cil",
			"lowir", "ssair", "反汇编", "伪代码", "反编译", "结构体恢复", "调用图",
		}),
		aitool.WithCallback(makeAnalyzeHandler()),
		strParam("path", "目标绝对路径", "", true),
		strParam("action", "分析动作: disasm|source|lift|structs|explain|calls|trace|addr2line|java", "", true,
			"disasm", "source", "lift", "structs", "explain", "calls", "trace", "addr2line", "java"),
		strParam("function", "函数名、sub_0xADDR、fn:0xADDR:name；action=disasm 时支持逗号分隔多函数", "", false),
		strParam("address", "虚拟地址或符号名（explain/addr2line 必填；disasm/source/lift/trace 可选）", "", false),
		strParam("size", "按 address 反汇编/提升时的字节大小", "", false),
		strParam("range", "START:END 或 START-END 地址范围（disasm）", "", false),
		strParam("section", "目标节名（lift/disasm）", "", false),
		strParam("mode", "action=lift 的目标表示层", "ssair", false, "asm", "lowir", "ssair", "source", "all"),
		strParam("asm_syntax", "汇编语法", "intel", false, "intel", "att"),
		strParam("annotate", "disasm 目标解析注解（逗号分隔 calls,imports,strings）", "", false),
		boolParam("jump_tables", "disasm 时恢复 switch 跳表", false),
		boolParam("code_only", "source 省略内联数据初始化块", false),
		boolParam("self_contained", "source 打包入口可达的传递被调函数", false),
		boolParam("callers", "lift 时扩展调用者上下文", false),
		boolParam("callees", "lift 时扩展被调函数上下文", false),
		boolParam("class_scope", "lift 时扩展类作用域上下文", false),
		intParam("depth", "action=calls 跳数（0 表示全部可达）", 1, 0, 16),
		boolParam("reverse", "action=calls 反向查调用者", false),
		boolParam("all", "action=disasm 反汇编全部可执行节，或 action=calls 返回全图边（受 limit 约束）", false),
		strParam("struct_name", "action=structs 按结构体名或 struct:... ID 过滤", "", false),
		intParam("min_fields", "action=structs 最小字段数", 2, 1, -1),
		strParam("class_name", "action=java 目标类名", "", false),
		boolParam("decompile", "action=java 反编译该类源码", false),
		intParam("jdk_version", "action=java Multi-Release JAR JDK 版本覆盖", 0, 0, -1),
		intParam("line", "action=trace 伪源码行号", 0, 0, -1),
		boolParam("inline", "action=addr2line 展开内联栈", false),
		strParam("detail", "详细级别；留空时 structs 及未指定 class_name 的 java 用 summary，其余用 full",
			"", false, "", "summary", "body", "full"),
		intParam("limit", "列表/指令上限", 200, 1, 2000),
		intParam("offset", "分页偏移", 0, 0, -1),
	)

	registerWithTarget("reify_search", 90,
		aitool.WithVerboseName("Reify Binary Search & Data"),
		aitool.WithVerboseNameZh("二进制搜索、交叉引用与数据读取"),
		aitool.WithDescription("在二进制中按值搜索字符串/常量/字节（search）、枚举可打印字符串并关联引用（strings）、查找地址交叉引用（xref）、按类型解码内存/文件数据（extract）、解析定步长结构体数组表（table）及十六进制转储（dump）。"),
		aitool.WithKeywords([]string{
			"reify", "strings", "search", "constants", "xref", "extract", "table",
			"dump", "hexdump", "交叉引用", "字符串提取", "常量搜索", "数据读取",
		}),
		aitool.WithCallback(makeSearchHandler()),
		strParam("path", "目标绝对路径", "", true),
		strParam("action", "操作类型: search|strings|xref|extract|table|dump", "", true,
			"search", "strings", "xref", "extract", "table", "dump"),
		strParam("value", "action=search 查找值", "", false),
		strParam("kind", "search/extract 类型（如 string_c, u8, u16, u32, u64, i32, i64, f32, f64, ptr, bytes, utf16le）", "", false),
		boolParam("substring", "search 子串匹配", false),
		boolParam("regex", "search 正则匹配", false),
		boolParam("case_insensitive", "search 忽略大小写", false),
		intParam("min_len", "strings/search 最小长度", 4, 1, -1),
		strParam("encoding", "字符串编码", "ascii", false, "ascii", "utf8", "utf16le", "utf16be"),
		strArrayParam("sections", "限定扫描节列表"),
		boolParam("with_refs", "strings/search 附带引用列表", false),
		strParam("used_by", "strings 仅返回被指定函数引用的字符串", "", false),
		strParam("address", "单地址（xref/extract/table/dump）", "", false),
		strArrayParam("addresses", "批量地址列表（xref/extract）"),
		strParam("sources", "xref 来源（all 或逗号分隔 insn,reloc,got,data）", "all", false),
		strParam("from_strings", "xref 按匹配字符串地址自动展开目标", "", false),
		boolParam("with_values", "xref 解码命中目标值", false),
		strParam("section", "dump/extract 目标节名", "", false),
		intParam("size", "dump/extract 读取字节数", 0, 0, -1),
		intParam("max_bytes", "dump/extract 返回字节上限", 4096, 1, 65536),
		boolParam("file_offset", "dump/extract 将 address 视为文件偏移", false),
		intParam("context", "extract/search 前后字节上下文窗口", 0, 0, 4096),
		intParam("stride", "action=table 行跨距", 0, 0, -1),
		intParam("count", "action=table 行数", 0, 0, -1),
		strArrayParam("fields", "action=table 字段名列表"),
		boolParam("resolve_relocations", "action=table 解析重定位", false),
		boolParam("deref_string", "action=table 解引用指针为字符串", false),
		boolParam("allow_zero_rows", "action=table 允许空结果", false),
		intParam("limit", "结果上限", 100, 1, 2000),
		intParam("offset", "分页偏移", 0, 0, -1),
		strParam("detail", "详细级别: summary|body|full", "full", false, "summary", "body", "full"),
	)

	register("reify_project",
		aitool.WithVerboseName("Reify Project Store"),
		aitool.WithVerboseNameZh("Reify 持久化分析库管理"),
		aitool.WithDescription("创建、列举、统计、增量分析、读取和清理基于 SQLite 的 Reify 持久化分析库，用于大体积二进制（>10 MiB）跨多轮分析复用已恢复函数、反汇编、IR 与伪代码。"),
		aitool.WithKeywords([]string{
			"reify", "project", "store", "cache", "binary",
			"持久化", "分析库", "大文件缓存",
		}),
		aitool.WithCallback(makeProjectHandler()),
		strParam("op", "管理操作: create|list|stats|analyze|read|gc（不暴露破坏性 clear）", "", true,
			"create", "list", "stats", "analyze", "read", "gc"),
		strParam("store", "项目库目录/路径", "", false),
		strParam("path", "目标二进制路径（op=create 必填）", "", false),
		strParam("id", "项目/镜像 ID（stats/analyze/read/gc 可选）", "", false),
		strParam("function", "op=analyze/read 目标函数", "", false),
		strParam("mode", "op=read 表示层（source|ssair）", "", false, "", "source", "ssair"),
		intParam("limit", "列表上限", 100, 1, 2000),
		intParam("offset", "分页偏移", 0, 0, -1),
		intParam("workers", "并行 worker 数（0 使用默认值）", 0, 0, -1),
		boolParam("fast", "启用快速分析路径", false),
		boolParam("all", "op=analyze 时分析全部函数", false),
		boolParam("force", "op=analyze 时强制重新计算", false),
		intParam("max_functions", "op=analyze 最大函数数（0 表示使用 limit）", 0, 0, -1),
		strParam("max_size", "op=gc 容量上限（如 2GB）", "", false),
		strParam("older_than", "op=gc 过期时间（如 7d）", "", false),
		boolParam("dry_run", "op=gc 仅报告清理计划", true),
		boolParam("hex", "地址与偏移字段输出为 0x... 字符串", true),
		intParam("timeout_seconds", "超时时间（秒）", 180, 1, 600),
	)

	return factory.Tools()
}

func strParam(name, desc, def string, required bool, enum ...string) aitool.ToolOption {
	opts := []aitool.PropertyOption{aitool.WithParam_Description(desc)}
	if required {
		opts = append(opts, aitool.WithParam_Required(true))
	} else {
		opts = append(opts, aitool.WithParam_Default(def))
	}
	if len(enum) > 0 {
		opts = append(opts, aitool.WithParam_EnumString(enum...))
	}
	return aitool.WithStringParam(name, opts...)
}

func intParam(name, desc string, def, min, max int) aitool.ToolOption {
	opts := []aitool.PropertyOption{
		aitool.WithParam_Description(desc),
		aitool.WithParam_Default(def),
	}
	if min != math.MinInt {
		opts = append(opts, aitool.WithParam_Min(float64(min)))
	}
	if max >= 0 {
		opts = append(opts, aitool.WithParam_Max(float64(max)))
	}
	return aitool.WithIntegerParam(name, opts...)
}

func boolParam(name, desc string, def bool) aitool.ToolOption {
	return aitool.WithBoolParam(name,
		aitool.WithParam_Description(desc),
		aitool.WithParam_Default(def),
	)
}

func strArrayParam(name, desc string) aitool.ToolOption {
	return aitool.WithStringArrayParam(name, aitool.WithParam_Description(desc))
}

// targetSchemaOptions defines the firmware/target parameters shared by
// reify_inspect, reify_analyze and reify_search.
func targetSchemaOptions(defaultTimeoutSeconds int) []aitool.ToolOption {
	bitsOpts := []aitool.PropertyOption{
		aitool.WithParam_Description("目标位宽（16/32/64，0 表示自动识别）"),
		aitool.WithParam_Default(0),
		aitool.WithParam_Enum(0, 16, 32, 64),
	}
	return []aitool.ToolOption{
		strParam("loader", "强制加载器类型（空字符串自动识别）", "", false,
			"", "elf", "pe", "macho", "coff", "archive", "mz", "wasm", "raw", "ihex", "srec"),
		strParam("arch", "目标架构（raw/firmware 输入需要显式指定）", "", false),
		aitool.WithIntegerParam("bits", bitsOpts...),
		strParam("endian", "目标字节序（空字符串自动识别）", "", false, "", "little", "big"),
		strParam("base_addr", "加载基址（十进制或 0x 前缀十六进制）", "", false),
		strParam("target_mode", "目标模式（如 thumb）", "", false),
		strParam("store", "Reify 持久化存储目录（缓存与项目库）", "", false),
		boolParam("hex", "地址与偏移字段输出为 0x... 字符串", true),
		intParam("timeout_seconds", "超时时间（秒，1-600）", defaultTimeoutSeconds, 1, 600),
	}
}
