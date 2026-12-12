package java2ssa

import (
	"strings"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
	tj "github.com/yaklang/yaklang/common/yak/java/template2java"
	tl "github.com/yaklang/yaklang/common/yak/templateLanguage"

	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/sca"
	"github.com/yaklang/yaklang/common/utils/filesys"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
	"github.com/yaklang/yaklang/common/yak/ssa"
)

var _ ssa.PreHandlerAnalyzer = &SSABuilder{}

func (s *SSABuilder) PreHandlerFile(ast ssa.FrontAST, editor *memedit.MemEditor, builder *ssa.FunctionBuilder) {
	builder.GetProgram().GetApplication().Build(ast, editor, builder)
}

func (s *SSABuilder) PreHandlerProject(fileSystem fi.FileSystem, ast ssa.FrontAST, fb *ssa.FunctionBuilder, editor *memedit.MemEditor) error {
	prog := fb.GetProgram()
	if prog == nil {
		log.Errorf("program is nil")
		return nil
	}
	filename := editor.GetFilename()
	// pom.xml
	if strings.TrimLeft(filename, string(fileSystem.GetSeparators())) == "pom.xml" {
		fb.SetEditor(editor)
		vfs := filesys.NewVirtualFs()
		vfs.AddFile(filename, editor.GetSourceCode())
		pkgs, err := sca.ScanFilesystem(vfs)
		if err != nil {
			log.Warnf("scan pom.xml error: %v", err)
		}
		prog.AppendSCAPackages(pkgs...)
		fb.GenerateDependence(pkgs, filename)
	}

	saveExtraFile := func(path string) {
		prog.SetExtraFile(path, editor.GetIrSourceHash())
	}
	path := editor.GetUrl()
	switch strings.ToLower(fileSystem.Ext(path)) {
	case ".java":
		build := prog.Build
		if build == nil {
			if app := prog.GetApplication(); app != nil {
				build = app.Build
			}
		}
		if build == nil {
			return utils.Errorf("program build is nil")
		}
		return build(ast, editor, fb)
	case ".jpg", ".png", ".gif", ".jpeg", ".css", ".js", ".avi", ".mp4", ".mp3", ".pdf", ".doc":
		return nil

	case ".properties":
		saveExtraFile(path)
		if err := prog.ParseProjectConfig([]byte(editor.GetSourceCode()), path, ssa.PROJECT_CONFIG_PROPERTIES); err != nil {
			return err
		}
	case ".yaml", ".yml":
		saveExtraFile(path)
		if err := prog.ParseProjectConfig([]byte(editor.GetSourceCode()), path, ssa.PROJECT_CONFIG_YAML); err != nil {
			return err
		}
	case ".jsp", ".jspx":
		// The prepare stage turns a page into Java and registers its template
		// ranges on the program. A registered page is already generated Java;
		// parsing it again as JSP would reject the compilation unit. The state
		// lives on the program, not in a marker searched in the text.
		// Preparation keys pages by filesystem path. GetUrl includes the
		// program name, and a basename lookup cannot distinguish two index.jsp
		// files. A miss here would feed generated Java back to the JSP parser.
		filePath := editor.GetFilePath()
		if prog.GetTemplate(strings.TrimPrefix(filePath, "/")) != nil ||
			prog.GetTemplate(filePath) != nil || prog.TryGetTemplate(path) != nil {
			src := editor.GetSourceCode()
			parseCache, releaseCache := prog.BorrowIncludeAntlrCacheForSource(s, len(src))
			ast, err := s.ParseAST(src, parseCache)
			releaseCache()
			if err != nil {
				log.Debugf("parse prepared jsp %s error: %v", path, err)
				return err
			}
			defer ssa.ReleaseASTRoot(ast)
			return prog.Build(ast, editor, fb)
		}
		info, err := tj.ConvertTemplateToJavaWithEditor(tj.JSP, editor)
		if err != nil {
			return utils.Errorf("convert jsp to java error: %v", err)
		}
		prog.SetTemplate(path, info)
		if err := s.buildGeneratedTemplateJava(prog, fb, path, info); err != nil {
			log.Debugf("parse jsp file %s error: %v", path, err)
			return err
		}
	default:
		if isFreemarkerFile(prog, path) {
			var info tl.TemplateGeneratedInfo
			info, err := tj.ConvertTemplateToJavaWithEditor(tj.Freemarker, editor)
			if err != nil {
				return utils.Errorf("convert freemarker to java error: %v", err)
			}
			prog.SetTemplate(path, info)
			saveExtraFile(path)
			if err := s.buildGeneratedTemplateJava(prog, fb, path, info); err != nil {
				return err
			}
			return nil
		}
		saveExtraFile(path)
	}
	return nil
}

func (s *SSABuilder) buildGeneratedTemplateJava(prog *ssa.Program, fb *ssa.FunctionBuilder, path string, info tl.TemplateGeneratedInfo) error {
	content := info.GetContent()
	parseCache, releaseCache := prog.BorrowIncludeAntlrCacheForSource(s, len(content))
	ast, err := s.ParseAST(content, parseCache)
	releaseCache()
	if err != nil {
		return err
	}
	defer ssa.ReleaseASTRoot(ast)

	templateEditor := prog.CreateEditor([]byte(content), path)
	return prog.Build(ast, templateEditor, fb)
}
