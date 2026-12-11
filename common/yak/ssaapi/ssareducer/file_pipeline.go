package ssareducer

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/yak/ssa"
	"github.com/yaklang/yaklang/common/yak/ssaapi/ssaconfig"
)

type ASTSequenceType = ssaconfig.ASTSequenceType

const (
	OutOfOrder             = ssaconfig.OutOfOrder
	defaultPipeConcurrency = 10
	maxSourceQueueSize     = 8192
)

const maxFileSize = 5 * 1024 * 1024 // 5MB

// pipeInitBufSize caps source-content queue capacity before AST parse. Parsed
// AST retention is separately bounded by astBuildWindowSize in OutOfOrder mode.
func pipeInitBufSize(pathCount, compileConcurrency int) int {
	if pathCount < 1 {
		pathCount = 1
	}
	workers := effectivePipeConcurrency(compileConcurrency)
	cand := workers * 2
	if cand < 8 {
		cand = 8
	}
	if raw := strings.TrimSpace(os.Getenv("YAK_SSA_AST_IN_FLIGHT_FILES")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			cand = v
		}
	}
	if cand < 1 {
		cand = 1
	}
	if cand > maxSourceQueueSize {
		cand = maxSourceQueueSize
	}
	if pathCount < cand {
		return pathCount
	}
	return cand
}

func effectivePipeConcurrency(concurrency int) int {
	if concurrency > 0 {
		return concurrency
	}
	return defaultPipeConcurrency
}

func astBuildWindowSize(compileConcurrency int, override int) int {
	if raw := strings.TrimSpace(os.Getenv("YAK_SSA_AST_BUILD_WINDOW_FILES")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			if v < 1 {
				return 1
			}
			return v
		}
	}
	if override > 0 {
		return override
	}
	window := effectivePipeConcurrency(compileConcurrency)
	if window < 1 {
		return 1
	}
	return window
}

type FileHandler func(path string, content []byte)

type FileStatus int

const (
	None FileStatus = iota
	FileStatusSuccess
	FileStatusFsError
	FileParseASTError
	FileParseASTSuccess
	// FileStatusUnsupportedSyntax is a file the language front end recognizes
	// but cannot parse, such as Python 2 source. It is skipped on purpose and
	// must not be reported as an engine parse failure.
	FileStatusUnsupportedSyntax
)

// UnsupportedSyntaxError lets a language front end classify a parse failure it
// will never handle. The pipeline then skips the file with one diagnostic
// instead of logging a parse error for every vendored legacy file.
type UnsupportedSyntaxError interface {
	error
	UnsupportedSyntaxReason() string
}

// UnsupportedSyntaxReason returns the skip reason when err is a classified
// unsupported-syntax error, and "" otherwise.
func UnsupportedSyntaxReason(err error) string {
	if err == nil {
		return ""
	}
	var target UnsupportedSyntaxError
	if errors.As(err, &target) {
		return target.UnsupportedSyntaxReason()
	}
	return ""
}

type FileContent struct {
	Path        string
	Content     []byte
	AST         ssa.FrontAST
	Status      FileStatus
	Err         error
	Editor      *memedit.MemEditor
	Duration    time.Duration
	releaseOnce sync.Once
	release     func()
}

func (f *FileContent) setRelease(release func()) {
	if f == nil {
		return
	}
	f.release = release
}

func (f *FileContent) Release() {
	if f == nil || f.release == nil {
		return
	}
	f.releaseOnce.Do(f.release)
}

func FilesHandler(
	ctx context.Context,
	filesystem filesys_interface.FileSystem,
	paths []string,
	handler func(path string, content []byte, store *utils.SafeMap[any]) (ssa.FrontAST, error),
	initWorker func() *utils.SafeMap[any],
	concurrency int,
	astBuildWindowOverride int,
) <-chan *FileContent {
	if ctx == nil {
		ctx = context.Background()
	}
	concurrency = effectivePipeConcurrency(concurrency)

	readFile := func(path string) *FileContent {
		info, err := filesystem.Stat(path)
		if err != nil {
			log.Errorf("stat file[%s] error: %s", path, err)
			return &FileContent{
				Path:   path,
				Err:    err,
				Status: FileStatusFsError,
			}
		}
		if info.Size() > maxFileSize {
			err := utils.Errorf("file size %d exceeds max limit %d", info.Size(), maxFileSize)
			log.Errorf("%s %s", err, path)
			return &FileContent{
				Path:   path,
				Err:    err,
				Status: FileStatusFsError,
			}
		}

		content, err := filesystem.ReadFile(path)
		if err != nil {
			log.Errorf("read file[%s] error: %s", path, err)
			return &FileContent{
				Path:   path,
				Err:    err,
				Status: FileStatusFsError,
			}
		}
		return &FileContent{
			Path:    path,
			Content: content,
			Err:     err,
			Status:  FileStatusSuccess,
		}
	}

	parseFile := func(fileContent *FileContent, store *utils.SafeMap[any]) *FileContent {
		if fileContent.Status == FileStatusFsError {
			return fileContent
		}
		start := time.Now()
		ast, err := handler(fileContent.Path, fileContent.Content, store)
		fileContent.Duration = time.Since(start)
		fileContent.AST = ast
		fileContent.Err = err
		if err != nil {
			if reason := UnsupportedSyntaxReason(err); reason != "" {
				log.Infof("skip file[%s]: %s", fileContent.Path, reason)
				fileContent.Status = FileStatusUnsupportedSyntax
			} else {
				log.Errorf("parse file[%s] error: %s", fileContent.Path, err)
				fileContent.Status = FileParseASTError
			}
		} else {
			fileContent.Status = FileParseASTSuccess
		}
		return fileContent
	}

	// Parse concurrently but deliver ASTs in sorted path order.  PreHandler
	// registers globals and imports while it consumes this stream; letting
	// completion order decide that order made the persisted IR depend on
	// goroutine scheduling.  A chunk keeps memory bounded by the AST window
	// while preserving full parallelism inside the chunk.
	window := astBuildWindowSize(concurrency, astBuildWindowOverride)
	parseConcurrency := window
	if parseConcurrency < 1 {
		parseConcurrency = 1
	}
	workers := concurrency
	if workers > parseConcurrency {
		workers = parseConcurrency
	}
	if workers < 1 {
		workers = 1
	}

	// Callers hand us a dependency-ordered file list (topological compile
	// units, then sorted files).  Preserve that order; sorting here would put
	// an importer before the package it embeds and break field resolution.
	sortedPaths := paths
	out := make(chan *FileContent)
	go func() {
		defer close(out)
		var store *utils.SafeMap[any]
		if initWorker != nil {
			store = initWorker()
		}
		for start := 0; start < len(sortedPaths); start += parseConcurrency {
			end := start + parseConcurrency
			if end > len(sortedPaths) {
				end = len(sortedPaths)
			}
			chunk := sortedPaths[start:end]
			results := make([]*FileContent, len(chunk))
			var wg sync.WaitGroup
			sem := make(chan struct{}, workers)
			for i, path := range chunk {
				wg.Add(1)
				go func(i int, path string) {
					defer wg.Done()
					sem <- struct{}{}
					defer func() { <-sem }()
					results[i] = parseFile(readFile(path), store)
				}(i, path)
			}
			wg.Wait()
			for _, fc := range results {
				select {
				case out <- fc:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out
}
