package ssa

import (
	"runtime"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
)

type dirPkgSlot struct {
	gid  uint64
	lib  *Program
	err  error
	done chan struct{}
}

func currentGoroutineID() uint64 {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	var id uint64
	for _, c := range buf[:n] {
		if c < '0' || c > '9' {
			if id != 0 {
				return id
			}
			continue
		}
		id = id*10 + uint64(c-'0')
	}
	return id
}

func (b *FunctionBuilder) includeProgramInStack(prog *Program) bool {
	if b == nil || prog == nil {
		return false
	}
	found := false
	b.includeStack.ForeachStack(func(p *Program) bool {
		if p == prog {
			found = true
			return false
		}
		return true
	})
	return found
}

func (b *FunctionBuilder) AddIncludePath(path string) {
	p := b.GetProgram()
	p.Loader.AddIncludePath(path)
}

func (b *FunctionBuilder) BuildFilePackage(filename string, once bool) error {
	_, err := b.BuildIncludedProgram(filename, once)
	return err
}

// BuildIncludedProgram returns the program selected by the include loader.
// Skipped or failed loads never publish a new dependency.
func (b *FunctionBuilder) BuildIncludedProgram(filename string, once bool) (*Program, error) {
	p := b.GetProgram()
	includePaths := p.GetIncludeFiles()
	dir := b.GetEditor().GetFolderPath()
	p.Loader.AddIncludePath(dir)
	currentMode := b.Included
	defer func() {
		b.Included = currentMode
		p.Loader.SetIncludePaths(includePaths)
	}()

	log.Debugf("[INCLUDE] 开始处理 include: %s (once=%v)", filename, once)

	_, editor, err := p.Loader.LoadFilePackage(filename, once)
	if err != nil {
		log.Debugf("[INCLUDE] 加载文件失败: %s, error: %v", filename, err)
		return nil, err
	}
	mainProgram := b.GetProgram().GetApplication()
	editor = mainProgram.CreateEditor([]byte(editor.GetSourceCode()), filename)
	fileHash := editor.GetPureSourceHash()

	log.Debugf("[INCLUDE] 文件: %s, hash: %s", filename, fileHash)

	subProg, exist := mainProgram.UpStream.Get(fileHash)
	if exist {
		log.Debugf("[INCLUDE] ✓ 缓存命中! 文件: %s (hash: %s) 从缓存读取，跳过编译", filename, fileHash)
		// The caller pushes a file only after its lazy work finishes. A
		// cycle spanning several builders can return here before that push.
		// Only the owner may skip the drain. Other workers must still wait.
		owner := subProg.lazyDrainOwner.Load()
		if b.includeProgramInStack(subProg) || (owner != 0 && owner == currentGoroutineID()) {
			log.Debugf("[INCLUDE] cycle detected for %s (hash: %s), skip LazyBuild", filename, fileHash)
			return nil, nil
		}
		subProg.LazyBuild()
		b.includeStack.Push(subProg)
		return subProg, nil
	}

	log.Debugf("[INCLUDE] ✗ 缓存未命中! 文件: %s (hash: %s) 需要重新编译", filename, fileHash)
	//针对yak这种，不经过lazyBuild，就需要进行特殊处理，如果我们没有拿到，但是符合后缀，我们就
	languageConfig := mainProgram.config
	if !languageConfig.ShouldBuild(filename) {
		log.Debugf("[INCLUDE] 跳过构建: %s (不符合构建条件)", filename)
		return nil, nil
	}

	log.Debugf("[INCLUDE] >>> 开始编译: %s <<<", filename)

	// 创建子程序用于存储include文件的编译结果
	program := mainProgram.GetSubProgram(fileHash)
	builder := program.GetAndCreateFunctionBuilder("", string(MainFunctionName))

	languageBuilder := languageConfig.LanguageBuilder
	if languageBuilder == nil {
		log.Errorf("language builder is nil")
		return nil, nil
	}

	// 解析AST
	// A nil cache uses the generated parser's global DFA, which is not
	// safe for concurrent includes. Borrow a pooled per-Program AntlrCache instead
	// of deserializing ATNs on every included file.
	src := editor.GetSourceCode()
	includeCache, releaseIncludeCache := mainProgram.BorrowIncludeAntlrCacheForSource(languageBuilder, len(src))
	ast, err := ParseSourceFile(languageBuilder, editor.GetUrl(), src, includeCache)
	releaseIncludeCache()
	if err != nil {
		log.Debugf("[INCLUDE] 解析AST失败: %s, error: %v", filename, err)
		return nil, utils.Errorf("parse file %s error: %v", filename, err)
	}

	// 直接使用mainProgram.Build编译，它会自动处理PreHandler和正式Build
	err = mainProgram.Build(ast, editor, builder)
	if err != nil {
		log.Debugf("[INCLUDE] 构建失败: %s, error: %v", filename, err)
		return nil, err
	}

	program.LazyBuild()
	builder.Finish()
	b.includeStack.Push(program)

	log.Debugf("[INCLUDE] <<< 编译完成: %s >>>", filename)

	// 修复：将子程序的编译结果存入缓存
	log.Debugf("[INCLUDE] 将文件 %s 的编译结果存入缓存 (hash: %s)", filename, fileHash)
	mainProgram.UpStream.Set(fileHash, program) // program是子程序，不是mainProgram
	log.Debugf("[INCLUDE] ✓ 缓存已更新! 下次include %s 将直接使用缓存", filename)

	return program, nil
}

func (app *Program) dirPkgOwnerDepth(gid uint64) int {
	if app == nil || gid == 0 {
		return 0
	}
	app.dirPkgDepthMu.Lock()
	defer app.dirPkgDepthMu.Unlock()
	return app.dirPkgDepth[gid]
}

func (app *Program) addDirPkgOwner(gid uint64, delta int) {
	if app == nil || gid == 0 || delta == 0 {
		return
	}
	app.dirPkgDepthMu.Lock()
	defer app.dirPkgDepthMu.Unlock()
	if app.dirPkgDepth == nil {
		app.dirPkgDepth = make(map[uint64]int)
	}
	n := app.dirPkgDepth[gid] + delta
	if n <= 0 {
		delete(app.dirPkgDepth, gid)
		return
	}
	app.dirPkgDepth[gid] = n
}

// OccupyDirectoryPackage marks this goroutine as the prehandle owner of key
// until release. The mark is not a dirPkgSlots entry: BuildDirectoryPackage
// must still be able to compile a package that nobody is currently inside.
// A gid of 0 cannot be told apart from other callers, so it does not occupy.
func (app *Program) OccupyDirectoryPackage(key string) func() {
	if app == nil || key == "" {
		return func() {}
	}
	gid := currentGoroutineID()
	if gid == 0 {
		return func() {}
	}
	if _, loaded := app.dirPkgPrehandle.LoadOrStore(key, gid); loaded {
		return func() {}
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			app.dirPkgPrehandle.Delete(key)
		})
	}
}

// DirectoryPackageInProgress reports whether another goroutine is inside
// key's prehandle. The caller's own occupation is not in progress.
func (app *Program) DirectoryPackageInProgress(key string) bool {
	if app == nil || key == "" {
		return false
	}
	actual, ok := app.dirPkgPrehandle.Load(key)
	if !ok || actual == nil {
		return false
	}
	gid, _ := actual.(uint64)
	return gid != 0 && gid != currentGoroutineID()
}

func (b *FunctionBuilder) BuildDirectoryPackage(name []string, once bool) (*Program, error) {
	p := b.GetProgram()
	if p == nil {
		return nil, utils.Errorf("program is nil")
	}
	app := p.GetApplication()
	if app == nil {
		app = p
	}
	key := strings.Join(name, ".")
	gid := currentGoroutineID()
	// depth is sampled before this call becomes an owner. A goroutine that
	// already owns some directory package must not receive on another
	// slot: the two owners can be compiling packages that import each other.
	depth := app.dirPkgOwnerDepth(gid)
	slot := &dirPkgSlot{gid: gid, done: make(chan struct{})}
	actual, loaded := app.dirPkgSlots.LoadOrStore(key, slot)
	if loaded {
		existing := actual.(*dirPkgSlot)
		if existing.gid == gid {
			// This compile is already on the stack. Waiting here deadlocks a cycle.
			if existing.lib != nil {
				return existing.lib, nil
			}
			return nil, utils.Errorf("directory package %s reentered before publish", key)
		}
		if depth > 0 {
			// The other goroutine owns this name and may be waiting on a
			// package this goroutine owns. Do not wait. The in-project
			// library was created before prehandle; hand that back. Otherwise
			// the caller falls through to GetOrCreateLibrary.
			if lib, _ := app.GetLibrary(key); lib != nil {
				return lib, nil
			}
			return nil, utils.Errorf("directory package %s is being compiled by another goroutine", key)
		}
		<-existing.done
		return existing.lib, existing.err
	}
	// Do not publish an empty library first. Callers treat a non-nil
	// return as the compiled package, and an empty placeholder hides
	// the real one (rule checks then miss the class).
	// Only an owner increments depth, and only the outermost wait is a
	// goroutine that owns nothing. Owners therefore cannot wait on each
	// other, and every waiter is waiting for an owner that runs to close.
	app.addDirPkgOwner(gid, 1)
	published := false
	defer func() {
		if !published {
			if slot.err == nil {
				slot.err = utils.Errorf("directory package %s compile interrupted", key)
			}
			close(slot.done)
		}
		app.addDirPkgOwner(gid, -1)
	}()
	err := b.compileDirectoryPackage(name, once)
	lib, _ := app.GetLibrary(key)
	if lib == nil && err == nil {
		err = utils.Errorf("Build package %v failed", name)
	}
	slot.lib = lib
	slot.err = err
	published = true
	close(slot.done)
	return lib, err
}

func (b *FunctionBuilder) compileDirectoryPackage(name []string, once bool) error {
	p := b.GetProgram()
	path := p.Loader.GetFilesysFileSystem().Join(name...)
	ch, err := p.Loader.LoadDirectoryPackage(path, once)
	if err != nil {
		return err
	}

	languageConfig := p.GetApplication().config
	languageBuilder := languageConfig.LanguageBuilder
	if languageBuilder == nil {
		return utils.Errorf("language builder is nil")
	}
	app := p.GetApplication()
	app.ProcessInfof("Build package %v", name)
	for v := range ch {
		_path := p.Loader.GetCurrentPath()
		p.Loader.SetCurrentPath(path)

		raw, err := p.Loader.GetFilesysFileSystem().ReadFile(v.FileName)
		if err != nil {
			log.Errorf("Build with file loader failed: %s", err)
			continue
		}
		src := string(raw)
		pkgCache, releasePkgCache := app.BorrowIncludeAntlrCacheForSource(languageBuilder, len(src))
		ast, err := ParseSourceFile(languageBuilder, v.FileName, src, pkgCache)
		releasePkgCache()
		if err != nil {
			log.Errorf("Parse file %s error: %v", v.FileName, err)
			continue
		}
		// var build
		build := app.Build
		if build != nil {
			err = build(ast, memedit.NewMemEditor(src), b)
		} else {
			log.Errorf("BUG: Build function is nil in package %s", p.Name)
		}
		p.Loader.SetCurrentPath(_path)

		if err != nil {
			// return err
			continue
		}
	}
	return nil
}
