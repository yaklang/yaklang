package ssaapi_test

import (
	"testing"

	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func TestHeaderOnlyProjectFlow(t *testing.T) {
	for _, header := range []string{"lib.hpp", "lib.h", "detail.hh", "include/component/lib.hpp", "lib/includes/detail.hh"} {
		for _, expr := range []string{"value", "3"} {
			t.Run(header+"/"+expr, func(t *testing.T) {
				checkObservedFiles(t, ssaconfig.CPP, map[string]string{
					"include/config.h": `#ifndef CONFIG_H
#define CONFIG_H
#define ENABLED 1
inline int extra() { return 2; }
#endif
`,
					header: `#ifndef LIB_H
#define LIB_H
#include <config.h>
#if ENABLED
int origin(){return 2;}
void observe(int v){}
inline void use(){int value=origin(); observe(` + expr + `);}
#endif
#endif
`}, expr == "value", observedFlowQuery, forwardObservedQuery)
			})
		}
	}
	t.Run("translation unit owns its header", func(t *testing.T) {
		checkObservedFiles(t, ssaconfig.CPP, map[string]string{
			"lib.hpp":  "int origin(){return 2;} void observe(int v){} inline void run(){ observe(origin()); }",
			"app.cpp":  "#include \"lib.hpp\"\nint main(){run();}",
			"unused.h": "void broken(",
		}, true, observedFlowQuery, forwardObservedQuery)
	})
}

func TestExtensionlessShellProject(t *testing.T) {
	for _, interpreter := range []string{"#!/bin/bash", "#!/usr/bin/env bash", "#!/usr/bin/env -S bash -e"} {
		for _, expr := range []string{"$v", "safe"} {
			t.Run(interpreter+"/"+expr, func(t *testing.T) {
				checkObservedFiles(t, ssaconfig.BASH, map[string]string{
					"bin/excluded": "#!/bin/bash\nnot a ( script",
					"scripts/tool": interpreter + `
origin() { printf '%s' "$1"; }
observe() { printf '%s' "$1"; }
run() {
 local v
 v="$(origin "$1")"
 observe "` + expr + `"
}
run "sample"
`,
					"doc":      "#!/usr/bin/python\nunsupported(",
					"notes":    "not ( a script",
					"lib.bash": "extra() { echo ok; }",
				}, expr == "$v", observedFlowQuery, forwardObservedQuery)
			})
		}
	}
}

func TestCppOrderedIncludeMacros(t *testing.T) {
	for _, use := range []string{"1", "0"} {
		for _, headers := range []string{`#include "base.hpp"
#include "api.hpp"`, `#include "api.hpp"`} {
			checkObservedFiles(t, ssaconfig.CPP, map[string]string{
				"base.hpp": `#ifndef BASE_HPP
#define BASE_HPP
#define FORWARD(x) (x)
#ifndef ENABLE
#define ENABLE 0
#endif
#endif`,
				"api.hpp": `#include "base.hpp"
int origin(){return 42;}
void observe(int v){}`,
				"unrelated.hpp": `#define UNRELATED 1`,
				"app.cpp": `#define ENABLE ` + use + "\n" + headers + `
void sample(){
    int v=origin();
#if ENABLE && !defined(UNRELATED)
    observe(FORWARD(v));
#else
    observe(6);
#endif
}`,
			}, use == "1", observedFlowQuery, forwardObservedQuery)
		}
	}
}
