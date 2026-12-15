package c2ssa

import (
	"errors"
	"io/fs"
	"path/filepath"
	"sync"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils/filesys"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/cfamily/preprocess"
)

func newCPreprocessFS(underlying fi.FileSystem) fi.FileSystem {
	config := preprocess.DefaultConfig()
	// In C a project header can define static and inline functions.
	// Follow actual includes in source order so their bodies are visible.
	config.InlineProjectHeaders = true
	for _, path := range config.ExternalIncludeDirs {
		root, err := preprocess.OpenExternalRoot(path)
		if err != nil {
			log.Warnf("c preprocess: skip external include root %q: %v", path, err)
			continue
		}
		config.ExternalIncludeFS = append(config.ExternalIncludeFS, &externalHeaderCache{
			FileSystem: root,
			files:      make(map[string]cachedHeader),
		})
	}
	config.ExternalIncludeDirs = []string{}
	project := preprocess.BuildProject(underlying, config)
	hookFS := filesys.NewHookFS(underlying)
	hookFS.AddReadHook(&filesys.ReadHook{
		Matcher: filesys.SuffixMatcher(".c"),
		AfterRead: func(ctx *filesys.ReadHookContext, data []byte) ([]byte, error) {
			src := string(data)
			out, err := project.PreprocessTU(ctx.Name, src)
			if err != nil {
				return nil, err
			}
			return []byte(out), nil
		},
	})
	return hookFS
}

type cachedHeader struct {
	content []byte
	err     error
}

// Each translation unit applies its own macro state. Only cache the raw
// headers and failed lookups from the external includes shared by the project.
type externalHeaderCache struct {
	fi.FileSystem
	mu    sync.Mutex
	files map[string]cachedHeader
	bytes int
}

func (c *externalHeaderCache) ReadFile(name string) ([]byte, error) {
	key := filepath.ToSlash(name)
	c.mu.Lock()
	defer c.mu.Unlock()
	if entry, ok := c.files[key]; ok {
		return entry.content, entry.err
	}
	content, err := c.FileSystem.ReadFile(name)
	const maxEntries = 4096
	const maxBytes = 16 << 20
	if len(c.files) < maxEntries && len(content) <= maxBytes-c.bytes &&
		(err == nil || errors.Is(err, fs.ErrNotExist)) {
		c.files[key] = cachedHeader{content, err}
		c.bytes += len(content)
	}
	return content, err
}
