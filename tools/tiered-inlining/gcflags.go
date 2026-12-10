// Command tiered-inlining prints package-scoped Go `-gcflags="<pkg>=-l"`
// arguments for tiered inlining release builds.
//
// Design principle:
//   - Keep Go's default inlining on ALL hot paths (std, runtime, YakVM, SSA
//     core, SyntaxFlow VM, yaklib, antlr/v4 runtime, lowhttp, utils, pcapx,
//     bin-parser, ai/ytoken, ai/rag/hnsw).
//   - Disable inlining (`-l`) ONLY on cold/generated/peripheral packages
//     (ANTLR generated parsers, language *2ssa frontends, gRPC, WSM, RPA,
//     crawler, openapi, heavy 3rd-party libs) to cut .text, .gopclntab, and
//     .rodata with zero hot-path runtime regression.
//
// Besides printing flags, the tool exposes a verification gate that keeps the
// profile honest:
//
//	--check-profiles   verifies every profile pattern actually matches packages
//	                   linked into the target binary (catches dead/inert rules).
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

// Profiles maps tiered-inlining profile names to package patterns that receive `-l`.
var Profiles = map[string][]string{
	// on: Verified cold/generated/peripheral package set (28 patterns).
	// Hot paths (std, runtime, yakvm, ssa, ssaapi, sfvm, yaklib, antlr/v4,
	// utils, pcapx, bin-parser, ai/ytoken, ai/rag/hnsw) stay at default inlining.
	// Every pattern must match at least one linked package in the full build
	// (enforced by --check-profiles in continuous CI).
	"on": {
		// generated ANTLR parsers & cold language frontends (*2ssa)
		"github.com/yaklang/yaklang/common/yak/csharp/...",
		"github.com/yaklang/yaklang/common/yak/rust/...",
		"github.com/yaklang/yaklang/common/yak/php/...",
		"github.com/yaklang/yaklang/common/yak/java/...",
		"github.com/yaklang/yaklang/common/yak/cpp/...",
		"github.com/yaklang/yaklang/common/yak/kotlin/...",
		"github.com/yaklang/yaklang/common/yak/scala/...",
		"github.com/yaklang/yaklang/common/yak/python/...",
		"github.com/yaklang/yaklang/common/yak/antlr4go/parser",
		"github.com/yaklang/yaklang/common/yak/antlr4c/parser",
		"github.com/yaklang/yaklang/common/yak/antlr4yak/parser",
		"github.com/yaklang/yaklang/common/yak/antlr4nasl/parser",
		"github.com/yaklang/yaklang/common/yak/antlr4Lua/parser",
		"github.com/yaklang/yaklang/common/syntaxflow/sf",
		"github.com/yaklang/yaklang/common/suricata/parser",
		"github.com/yaklang/yaklang/common/yak/typescript/frontend/ast",
		// heavy cold third-party / vendored libraries
		"github.com/xuri/excelize/v2/...",
		"github.com/go-rod/rod/...",
		"github.com/russross/blackfriday/v2/...",
		"github.com/yaklang/javajive/...",
		"github.com/yaklang/yaklang/common/lowtun/netstack/gvisor/...",
		"google.golang.org/grpc/...",
		"github.com/gopacket/gopacket/...",
		// peripheral / cold business packages
		"github.com/yaklang/yaklang/common/yakgrpc/...",
		"github.com/yaklang/yaklang/common/wsm/...",
		"github.com/yaklang/yaklang/common/rpa/...",
		"github.com/yaklang/yaklang/common/crawlerx/...",
		"github.com/yaklang/yaklang/common/openapi/...",
	},
}

// ProfilePatterns returns the ordered package patterns that receive `-l` for the
// requested profile. `off`/`default`/`none`/empty return nil.
func ProfilePatterns(profile string) ([]string, error) {
	p := strings.ToLower(strings.TrimSpace(profile))
	if p == "" || p == "off" || p == "default" || p == "none" {
		return nil, nil
	}
	pkgs, ok := Profiles[p]
	if !ok {
		return nil, fmt.Errorf("unknown tiered-inlining profile %q (supported: on, off)", profile)
	}
	out := make([]string, len(pkgs))
	copy(out, pkgs)
	return out, nil
}

// GCFlags returns the `-gcflags=<pattern>=-l` arguments for the requested profile.
func GCFlags(profile string) ([]string, error) {
	patterns, err := ProfilePatterns(profile)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(patterns))
	for _, pkg := range patterns {
		out = append(out, fmt.Sprintf("-gcflags=%s=-l", pkg))
	}
	return out, nil
}

// SplitTags splits a comma-separated build tag list, trimming whitespace and
// dropping empty entries.
func SplitTags(raw string) []string {
	var tags []string
	for _, tag := range strings.Split(raw, ",") {
		tag = strings.TrimSpace(tag)
		if tag != "" {
			tags = append(tags, tag)
		}
	}
	return tags
}

func main() {
	profile := flag.String("profile", "on", "profile name: on, off")
	checkProfiles := flag.Bool("check-profiles", false, "verify every profile pattern matches packages linked into the target binary")
	tags := flag.String("tags", "", "build tags for --check-profiles, e.g. gzip_embed or gzip_embed,irify_exclude")
	target := flag.String("target", "./common/yak/cmd", "target package for --check-profiles")
	flag.Parse()

	switch {
	case *checkProfiles:
		os.Exit(runCheckProfiles(os.Stdout, *profile, SplitTags(*tags), *target))
	default:
		flags, err := GCFlags(*profile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tiered-inlining: %v\n", err)
			os.Exit(1)
		}
		for _, f := range flags {
			fmt.Println(f)
		}
	}
}
