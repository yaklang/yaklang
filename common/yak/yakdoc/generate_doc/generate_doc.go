package main

import (
	"bytes"
	"encoding/gob"
	"flag"
	"io/ioutil"
	"os"
	"path/filepath"
	"strings"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak"
	"github.com/yaklang/yaklang/common/yak/yakdoc"
	"github.com/yaklang/yaklang/common/yak/yakdoc/overviewutil"
	"github.com/yaklang/yaklang/common/yak/yaklang"
	"github.com/yaklang/yaklang/tools/reflect-prune-link/linkfilter"
)

func main() {
	// -reflect-allowlist keeps doc.gob.zst aligned with the shipped binary: a
	// release built with `reflect-prune-link --profile allowlist` prunes the
	// reflect-only methods of non-allowlisted types, so the documentation must
	// not advertise them (Yakit autocomplete, `yakdoc` help and AI
	// loop_yaklangcode library selection all read this file).
	//
	// Default comes from YAK_DOC_REFLECT_ALLOWLIST; unset means "no filtering"
	// (stock toolchain), which keeps tier2/off pipelines byte-identical.
	reflectAllowlistPath := flag.String("reflect-allowlist", os.Getenv(yak.ReflectAllowlistEnvVar),
		"keep allowlist file (in tools/reflect-prune-link/keep_allowlist.txt format); filters reflect-pruned methods out of the generated doc")
	flag.Parse()

	args := flag.Args()
	if len(args) < 1 {
		return
	}
	outPath := args[0]

	opts := yak.DefaultDocumentHelperOptions()
	if path := strings.TrimSpace(*reflectAllowlistPath); path != "" {
		allowlist, err := linkfilter.LoadReflectAllowlist(path)
		if err != nil {
			log.Errorf("failed to load -reflect-allowlist %q: %v", path, err)
			os.Exit(1)
		}
		opts.ReflectAllowlist = allowlist
		log.Infof("reflect allowlist active: %d keep rules from %s", allowlist.Len(), path)
	}

	helper := yak.EngineToDocumentHelperWithOptions(yaklang.New(), opts)

	// 把 overviews/<lib>.md 首段烤进 ScriptLib.OverviewShort, 让运行时(AI loop)能零成本
	// 拼"库选择索引"。overviews 仍是唯一作者源, 仅增量几 KB 进 doc.gob.zst, 不新增 embed。
	// 关键词: OverviewShort 注入, overviews 首段, 库选择索引数据源
	injectOverviewShort(helper)

	var buf bytes.Buffer
	encoder := gob.NewEncoder(&buf)
	if err := encoder.Encode(&helper); err != nil {
		panic(err)
	}

	if newBuf, err := utils.ZstdCompress(buf.Bytes()); err != nil {
		panic(err)
	} else if err = ioutil.WriteFile(outPath, newBuf, 0o666); err != nil {
		panic(err)
	} else {
	}
}

// injectOverviewShort 从 overviews 目录派生每个库的一句话定位, 写入 helper.Libs[*].OverviewShort。
// overviews 目录用 yakdoc.GetProjectPath() 定位, 不依赖 go run 的当前工作目录。
func injectOverviewShort(helper *yakdoc.DocumentHelper) {
	if helper == nil || len(helper.Libs) == 0 {
		return
	}
	overviewsDir := filepath.Join(yakdoc.GetProjectPath(), "common", "yak", "yakdoc", "generate_web_doc", "overviews")
	overviews := overviewutil.LoadAll(overviewsDir)
	if len(overviews) == 0 {
		log.Warnf("no overviews loaded from %s; OverviewShort will be empty", overviewsDir)
		return
	}
	injected := 0
	for name, lib := range helper.Libs {
		if lib == nil {
			continue
		}
		full, ok := overviews[name]
		if !ok {
			continue
		}
		short := overviewutil.FirstParagraph(full)
		if short != "" {
			lib.OverviewShort = short
			injected++
		}
	}
	log.Infof("injected OverviewShort into %d/%d libraries", injected, len(helper.Libs))
}
