package sfvm

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/syntaxflow/sf"
	"github.com/yaklang/yaklang/common/utils"
	regexp_utils "github.com/yaklang/yaklang/common/utils/regexp-utils"
)

var errInvalidFileFilterRegexp = errors.New("invalid file filter regular expression")

func (y *SyntaxFlowVisitor) VisitFileFilterContent(raw sf.IFileFilterContentStatementContext) error {
	if y == nil || raw == nil {
		return nil
	}
	i, _ := raw.(*sf.FileFilterContentStatementContext)
	if i == nil {
		return nil
	}

	y.EmitCheckStackTop()
	var fileInput string // fileName or compiled reg expression for fileName
	var err error
	if i.FileFilterContentInput() != nil {
		fileInput, err = y.VisitFileFilterContentInput(i.FileFilterContentInput())
		if err != nil {
			return err
		}
	}

	if i.FileFilterContentMethod() != nil {
		err = y.VisitFileFilterContentMethod(i.FileFilterContentMethod(), fileInput)
	}
	if ref, ok := i.RefVariable().(*sf.RefVariableContext); ok {
		varName := y.VisitRefVariable(ref)
		y.EmitUpdate(varName)
	} else {
		y.EmitPop()
	}
	y.EmitPop()
	return err
}

func (y *SyntaxFlowVisitor) VisitFileFilterContentInput(raw sf.IFileFilterContentInputContext) (string, error) {
	if y == nil || raw == nil {
		return "", nil
	}
	i, _ := raw.(*sf.FileFilterContentInputContext)
	if i == nil {
		return "", nil
	}

	literal := i.RegexpLiteral()
	if name := i.FileName(); name != nil {
		// A single regexp literal can also parse as a fileName.
		parts := name.AllNameFilter()
		if len(parts) == 1 {
			literal = parts[0].RegexpLiteral()
		}
		if literal == nil {
			return name.GetText(), nil
		}
	}
	if literal == nil {
		return "", utils.Error("file filter content input is not identifier or regexp literal")
	}
	text := literal.GetText()
	pattern := text[1 : len(text)-1]
	if _, err := regexp.Compile(pattern); err != nil {
		return "", fmt.Errorf("%w: %v", invalidFileFilterRegexp(literal, pattern), err)
	}
	return pattern, nil
}

// isFileFilterMethod reports whether a field-call name is a chained file-filter
// method (regexp family). Only these are intercepted in $a.regexp(...) form;
// xpath/jsonpath keep their member-access meaning.
func isFileFilterMethod(name string) bool {
	switch strings.ToLower(name) {
	case "regexp", "re", "pattern_regex", "pattern-regex", "patternregex",
		"pattern_regex_not", "pattern-regex-not", "patternregexnot",
		"pattern_not_regex", "pattern-not-regex", "patternnotregex", "not_regexp", "not_re":
		return true
	}
	return false
}

func (y *SyntaxFlowVisitor) VisitFileFilterContentMethod(raw sf.IFileFilterContentMethodContext, fileInput string) error {
	if y == nil || raw == nil {
		return nil
	}
	i, _ := raw.(*sf.FileFilterContentMethodContext)
	if i == nil {
		return nil
	}

	paramMap := make(map[string]string)
	var paramList []string

	if ret := i.FileFilterContentMethodParam(); ret != nil {
		var err error
		paramMap, paramList, err = y.fileFilterContentParams(ret)
		if err != nil {
			return err
		}
	}

	m := i.Identifier().GetText()
	m = strings.ToLower(m)
	switch m {
	case "xpath":
		y.EmitFileFilterXpath(fileInput, paramMap, paramList)
	case "regexp", "re", "pattern_regex", "pattern-regex", "patternregex":
		// pattern_regex: Semgrep pattern-regex compatible alias of regexp/re.
		y.EmitFileFilterReg(fileInput, paramMap, paramList)
	case "pattern_regex_not", "pattern-regex-not", "patternregexnot":
		// pattern_regex_not: first param is positive, remaining are negative
		// (Semgrep pattern-regex + pattern-not-regex in one call).
		paramMap = SetFileFilterParam(paramMap, FileFilterParamPatternNotList)
		y.EmitFileFilterReg(fileInput, paramMap, paramList)
	case "pattern_not_regex", "pattern-not-regex", "patternnotregex", "not_regexp", "not_re":
		// Negative content regex (Semgrep pattern-not-regex). Marked for backends;
		// sfpattern treats hits as candidates for set-difference / post-filter.
		paramMap = SetFileFilterParam(paramMap, FileFilterParamPatternNot)
		y.EmitFileFilterReg(fileInput, paramMap, paramList)
	case "jsonpath", "json":
		y.EmitFileFilterJsonPath(fileInput, paramMap, paramList)
	default:
		return utils.Errorf("file filter method not support:%s", m)
	}
	return nil
}

func (y *SyntaxFlowVisitor) VisitFileFilterContentMethodParam(raw sf.IFileFilterContentMethodParamContext) (map[string]string, []string) {
	named, positional, err := y.fileFilterContentParams(raw)
	if err != nil {
		y.addSemanticError("%v", err)
	}
	return named, positional
}

func (y *SyntaxFlowVisitor) fileFilterContentParams(raw sf.IFileFilterContentMethodParamContext) (map[string]string, []string, error) {
	if y == nil || raw == nil {
		return nil, nil, nil
	}
	i, _ := raw.(*sf.FileFilterContentMethodParamContext)
	if i == nil {
		return nil, nil, nil
	}

	paramMap := make(map[string]string)
	var paramList []string
	for _, items := range i.AllFileFilterContentMethodParamItem() {
		item := items.(*sf.FileFilterContentMethodParamItemContext)
		value, err := y.fileFilterContentParamValue(item.FileFilterContentMethodParamValue())
		if err != nil {
			return nil, nil, err
		}
		if pk := item.FileFilterContentMethodParamKey(); pk != nil {
			key := pk.(*sf.FileFilterContentMethodParamKeyContext).Identifier().GetText()
			paramMap[key] = value
		} else {
			paramList = append(paramList, value)
		}
	}
	return paramMap, paramList, nil
}

func (y *SyntaxFlowVisitor) VisitFileFilterContentMethodParamValue(raw sf.IFileFilterContentMethodParamValueContext) string {
	value, err := y.fileFilterContentParamValue(raw)
	if err != nil {
		y.addSemanticError("%v", err)
	}
	return value
}

func (y *SyntaxFlowVisitor) fileFilterContentParamValue(raw sf.IFileFilterContentMethodParamValueContext) (string, error) {
	if y == nil || raw == nil {
		return "", nil
	}
	i, _ := raw.(*sf.FileFilterContentMethodParamValueContext)
	if i == nil {
		return "", nil
	}
	var text string
	if nameFilter := i.NameFilter(); nameFilter != nil {
		if literal := nameFilter.RegexpLiteral(); literal != nil {
			return fileFilterContentRegexp(literal)
		}
		text = nameFilter.GetText()
	} else if doc := i.HereDoc(); doc != nil {
		text = y.VisitHereDoc(doc)
	}
	if unquoted, err := strconv.Unquote(text); err == nil {
		return unquoted, nil
	}
	return text, nil
}

func fileFilterContentRegexp(literal sf.IRegexpLiteralContext) (string, error) {
	text := literal.GetText()
	pattern := text[1 : len(text)-1]
	if !regexp_utils.NewYakRegexpUtils(pattern).CanUse() {
		return "", invalidFileFilterRegexp(literal, pattern)
	}
	return pattern, nil
}

func invalidFileFilterRegexp(literal sf.IRegexpLiteralContext, pattern string) error {
	token := literal.GetStart()
	return fmt.Errorf("%w %q at line %d:%d", errInvalidFileFilterRegexp, pattern, token.GetLine(), token.GetColumn()+1)
}
