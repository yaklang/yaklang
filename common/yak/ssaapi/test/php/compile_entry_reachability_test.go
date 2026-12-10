package php

import (
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yaklang/yaklang/common/utils/filesys"
	"github.com/yaklang/yaklang/common/yak/ssaapi"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

func phpEntryReachabilityFS() *filesys.VirtualFS {
	vf := filesys.NewVirtualFs()
	vf.AddFile("src/app/index.php", `<?php
require __DIR__ . "/../lib/helper.php";

helper();
`)
	vf.AddFile("src/lib/helper.php", `<?php
function helper() {
    echo "hi";
}
`)
	vf.AddFile("src/other/other.php", `<?php
function other() {
    echo "other";
}
`)
	return vf
}

func phpCompiledFiles(programs ssaapi.Programs) []string {
	seen := make(map[string]struct{})
	for _, prog := range programs {
		for file := range prog.Program.FileList {
			seen[file] = struct{}{}
		}
	}
	files := make([]string, 0, len(seen))
	for file := range seen {
		files = append(files, file)
	}
	sort.Strings(files)
	return files
}

func phpHasFile(files []string, suffix string) bool {
	for _, file := range files {
		if strings.HasSuffix(file, suffix) {
			return true
		}
	}
	return false
}

// TestCompileEntryReachabilityPHP checks that a literal require keeps the
// required file and drops an unrelated script.
func TestCompileEntryReachabilityPHP(t *testing.T) {
	programs, err := ssaapi.ParseProjectWithFS(phpEntryReachabilityFS(),
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.PHP),
		ssaapi.WithFileSystemEntry("src/app/index.php"),
	)
	require.NoError(t, err)
	require.NotEmpty(t, programs)

	files := phpCompiledFiles(programs)
	require.True(t, phpHasFile(files, "src/app/index.php"))
	require.True(t, phpHasFile(files, "src/lib/helper.php"), "required file must compile: %v", files)
	require.False(t, phpHasFile(files, "src/other/other.php"), "unreachable file must not compile: %v", files)

	require.NotEmpty(t, programs[0].Ref("helper"), "required symbol must survive the cut")
}

func TestCompileEntryReachabilityPHPNoEntryCompilesAll(t *testing.T) {
	programs, err := ssaapi.ParseProjectWithFS(phpEntryReachabilityFS(),
		ssaapi.WithMemory(),
		ssaapi.WithLanguage(ssaconfig.PHP),
	)
	require.NoError(t, err)
	files := phpCompiledFiles(programs)
	require.True(t, phpHasFile(files, "src/lib/helper.php"))
	require.True(t, phpHasFile(files, "src/other/other.php"))
}
