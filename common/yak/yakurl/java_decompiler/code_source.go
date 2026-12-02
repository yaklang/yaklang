package java_decompiler

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/yaklang/javajive/classparser"
	"github.com/yaklang/yaklang/common/utils"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
)

// codeSource is a single JAR/WAR/EAR/ZIP archive or a local directory containing archives.
//
// It holds one filesystem that serves both the virtual tree and every read:
//   - archive roots use JarFS. ReadDir lists entries and expands nested
//     archives, ReadFile decompiles class entries and returns other entries
//     raw, Stat reports nested archives as directories.
//   - directory roots use ExpandedLocalFileSystem. It lists the local tree,
//     expands nested archives and decompiles loose class files.
//
// One view means listing, /class and /export always agree on the content and
// name of a bytecode entry.
type codeSource struct {
	rootPath    string
	isDirectory bool
	fs          fi.FileSystem
}

func newCodeSource(rootPath string) (*codeSource, error) {
	rootPath = filepath.Clean(rootPath)
	st, err := os.Stat(rootPath)
	if err != nil {
		return nil, utils.Wrapf(err, "failed to stat code source: %s", rootPath)
	}
	if st.IsDir() {
		return &codeSource{
			rootPath:    rootPath,
			isDirectory: true,
			fs:          javaclassparser.NewExpandedLocalFileSystem(),
		}, nil
	}
	jarFS, err := javaclassparser.NewJarFSFromLocal(rootPath)
	if err != nil {
		return nil, err
	}
	return &codeSource{
		rootPath:    rootPath,
		isDirectory: false,
		fs:          jarFS,
	}, nil
}

func (a *Action) resolveCodeSource(rootPath string) (*codeSource, error) {
	rootPath = filepath.Clean(rootPath)
	return a.codeSources.GetOrLoad(rootPath, func() (*codeSource, error) {
		return newCodeSource(rootPath)
	})
}

func (cs *codeSource) resolveFSPath(p string) string {
	if cs.isDirectory {
		clean := filepath.Clean(p)
		if filepath.IsAbs(clean) {
			return clean
		}
	}
	p = normalizeJarInternalPath(p)
	if cs.isDirectory {
		if p == "." {
			return cs.rootPath
		}
		return filepath.Join(cs.rootPath, filepath.FromSlash(p))
	}
	return p
}

func (cs *codeSource) listDirectory(relativeDir string) ([]fs.DirEntry, error) {
	return cs.fs.ReadDir(cs.resolveFSPath(relativeDir))
}

// readFile returns the content of one entry. Bytecode entries are decompiled;
// everything else, including nested archives, is read through the same
// filesystem that produced the listing.
func (cs *codeSource) readFile(relativePath string) ([]byte, error) {
	key := cs.pathKey(relativePath)
	if classPath := cs.sourceClassPath(key); classPath != "" {
		key = classPath
	}
	return cs.fs.ReadFile(cs.resolveFSPath(key))
}

func (cs *codeSource) stat(relativePath string) (fs.FileInfo, error) {
	key := cs.pathKey(relativePath)
	if classPath := cs.sourceClassPath(key); classPath != "" {
		key = classPath
	}
	return cs.fs.Stat(cs.resolveFSPath(key))
}

func (cs *codeSource) walkRoot() string {
	if cs.isDirectory {
		return cs.rootPath
	}
	return "."
}

func (cs *codeSource) exportBaseName() string {
	if cs.isDirectory {
		return filepath.Base(cs.rootPath)
	}
	_, name := filepath.Split(cs.rootPath)
	return strings.TrimSuffix(name, filepath.Ext(name))
}

func isSupportedArchiveRoot(path string) bool {
	return javaclassparserIsArchiveLeaf(path)
}

func validateCodeSourceRoot(rootPath string) error {
	st, err := os.Stat(rootPath)
	if err != nil {
		return utils.Wrapf(err, "code source not found: %s", rootPath)
	}
	if st.IsDir() {
		return nil
	}
	if isSupportedArchiveRoot(rootPath) {
		return nil
	}
	return utils.Errorf("unsupported code source: %s (expected directory or .jar/.war/.ear/.zip file)", rootPath)
}
