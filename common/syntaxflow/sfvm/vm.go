package sfvm

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/yaklang/antlr/v4"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/syntaxflow/sf"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/memedit"
	"github.com/yaklang/yaklang/common/utils/omap"
	"github.com/yaklang/yaklang/common/yak/antlr4util"
)

type SyntaxFlowVirtualMachine struct {
	config *Config

	vars          *omap.OrderedMap[string, Values]
	compileErrors antlr4util.SourceCodeErrors

	debug      bool
	frameMutex *sync.Mutex
	frames     []*SFFrame

	// compileCount is a test-only counter incremented on every real Compile
	// (not memoized lookup). Production code never reads it; ssaapi's sfCheck
	// memoization test asserts N duplicate texts -> +1 compile.
	compileCount int64
}

// CompileCount returns the test-only count of real Compile invocations on this
// VM. Production code never reads it.
func (s *SyntaxFlowVirtualMachine) CompileCount() int64 { return atomic.LoadInt64(&s.compileCount) }

// ResetCompileCount zeros the test-only compile counter and returns the previous value.
func (s *SyntaxFlowVirtualMachine) ResetCompileCount() int64 {
	return atomic.SwapInt64(&s.compileCount, 0)
}

func NewSyntaxFlowVirtualMachine(opts ...Option) *SyntaxFlowVirtualMachine {
	config := NewConfig(opts...)
	var vars *omap.OrderedMap[string, Values]
	if config.initialContextVars != nil {
		vars = config.initialContextVars
	} else {
		vars = omap.NewEmptyOrderedMap[string, Values]()
	}
	sfv := &SyntaxFlowVirtualMachine{
		vars:       vars,
		frameMutex: new(sync.Mutex),
		config:     config,
	}
	if config.debug {
		sfv.Debug(true)
	}
	return sfv
}

func (s *SyntaxFlowVirtualMachine) Debug(i ...bool) *SyntaxFlowVirtualMachine {
	if len(i) > 0 {
		s.debug = i[0]
	} else {
		s.debug = true
	}
	return s
}

func (s *SyntaxFlowVirtualMachine) Show() {
	for _, f := range s.frames {
		f.Show()
	}
}

func (f *SFFrame) Show() {
	fmt.Println("--------------------------")
	for idx, c := range f.Codes {
		fmt.Printf(" %4d| %v\n", idx, c.String())
	}
}

func (s *SyntaxFlowVirtualMachine) ForEachFrame(h func(frame *SFFrame)) {
	for _, i := range s.frames {
		h(i)
	}
}

func (s *SyntaxFlowVirtualMachine) Load(rule *schema.SyntaxFlowRule) (*SFFrame, bool, error) {
	var frame *SFFrame
	opcode, ok := ToOpCodes(rule.OpCodes)
	if ok {
		frame = newSfFrameEx(s.vars, rule.Content, opcode.Opcode, rule, s.config)
		frame.config = s.config
		frame.vm = s
		s.frames = append(s.frames, frame)
		return frame, false, nil
	} else {
		var err error
		frame, err = s.Compile(rule.Content)
		if err != nil {
			return nil, false, utils.Errorf("SyntaxFlow compile error: %v", err)
		}
		// Propagate compiled opcodes onto the caller's rule so later Load hits
		// the fast path in-process. Task-local scans intentionally keep these
		// rules out of the profile DB (see sf_query GetFrame).
		if rule != nil && frame != nil && frame.rule != nil && frame.rule.OpCodes != "" {
			rule.OpCodes = frame.rule.OpCodes
		}
		// compile only with rule.Content will lose original rule schema info
		// so set it back here
		newFrame := newSfFrameEx(s.vars, rule.Content, frame.Codes, rule, s.config)
		newFrame.config = s.config
		newFrame.vm = s
		return newFrame, true, nil
	}
}

func CompileRule(rule string) (*SFFrame, error) {
	vm := NewSyntaxFlowVirtualMachine()
	frame, err := vm.Compile(rule)
	return frame, err
}

func (s *SyntaxFlowVirtualMachine) Compile(text string) (frame *SFFrame, ret error) {
	if text == "" {
		return nil, utils.Errorf("SyntaxFlow compile error: text is nil")
	}
	atomic.AddInt64(&s.compileCount, 1)
	defer func() {
		if err := recover(); err != nil {
			ret = utils.Wrapf(utils.Error(err), "Panic for SyntaxFlow compile")
			frame = nil
		}
	}()
	errHandler := antlr4util.SimpleSyntaxErrorHandler(func(msg string, start, end *memedit.Position) {
		s.compileErrors = append(s.compileErrors, antlr4util.NewSourceCodeError(msg, start, end))
	})
	errLis := antlr4util.NewErrorListener(func(self *antlr4util.ErrorListener, recognizer antlr.Recognizer, offendingSymbol interface{}, line, column int, msg string, e antlr.RecognitionException) {
		antlr4util.StringSyntaxErrorHandler(self, recognizer, offendingSymbol, line, column, msg, e)
		errHandler(self, recognizer, offendingSymbol, line, column, msg, e)
	})

	lexer := sf.NewSyntaxFlowLexer(antlr.NewInputStream(text))
	lexer.RemoveErrorListeners()
	lexer.AddErrorListener(errLis)
	astParser := sf.NewSyntaxFlowParser(antlr.NewCommonTokenStream(lexer, antlr.TokenDefaultChannel))
	astParser.RemoveErrorListeners()
	astParser.AddErrorListener(errLis)

	result := NewSyntaxFlowVisitor()
	flow := astParser.Flow()
	// fmt.Printf("%v\n", flow.ToStringTree(astParser.RuleNames, astParser))
	if len(errLis.GetErrors()) > 0 {
		return nil, formatSyntaxFlowParseError(text, s.compileErrors)
	}
	result.rule.Content = text
	result.VisitFlow(flow)
	if semantic := result.SemanticErrors(); len(semantic) > 0 {
		return nil, utils.Errorf("SyntaxFlow compile error:\n  %s", strings.Join(semantic, "\n  "))
	}
	result.rule.OpCodes = result.ToString()
	frame = result.CreateFrame(s.vars)
	frame.config = s.config
	if len(result.verifyFsInfo) > 0 {
		frame.VerifyFsInfo = result.verifyFsInfo
	}
	frame.rule = result.rule
	frame.vm = s

	s.frames = append(s.frames, frame)

	return frame, nil
}

func (s *SyntaxFlowVirtualMachine) GetErrors() antlr4util.SourceCodeErrors {
	return s.GetCompileErrors()
}

func (s *SyntaxFlowVirtualMachine) GetCompileErrors() antlr4util.SourceCodeErrors {
	return s.compileErrors
}

func (s *SyntaxFlowVirtualMachine) Snapshot() *omap.OrderedMap[string, Values] {
	s.frameMutex.Lock()
	defer s.frameMutex.Unlock()
	return s.vars.Copy()
}

func (s *SyntaxFlowVirtualMachine) Feed(i Values) ([]*SFFrameResult, error) {
	s.frameMutex.Lock()
	defer s.frameMutex.Unlock()

	var errs error
	results := make([]*SFFrameResult, 0, len(s.frames))
	for _, frame := range s.frames {
		if res, err := frame.Feed(i); err != nil {
			errs = utils.JoinErrors(errs, err)
		} else {
			results = append(results, res)
		}
	}
	return results, errs
}

func (s *SyntaxFlowVirtualMachine) SetConfig(config *Config) {
	s.config = config
}

func (frame *SFFrame) Feed(i Values, opt ...Option) (*SFFrameResult, error) {
	// Subqueries can share this config. Restore the lexical environment
	// on every exit, including cancellation and errors.
	if c := frame.config; c != nil && len(opt) != 0 {
		vars, outer := c.initialContextVars, c.inherited
		defer func() { c.initialContextVars, c.inherited = vars, outer }()
	}
	for _, o := range opt {
		o(frame.config)
	}
	err := frame.exec(i)
	// exec flushes at entry, so these stacks hold only this feed's values.
	// Clearing them lets the fed graph be collected before the next unit feeds
	// the same frame; Stack.Free also drops the `last` link that otherwise
	// pinned the final anchor scope.
	frame.stack.Free()
	frame.conditionStack.Free()
	frame.anchorScope.Free()
	frame.errorSkipStack.Free()
	frame.popStack.Free()
	frame.result.rule = frame.rule
	return frame.result, err
}

func (s *SyntaxFlowVirtualMachine) GetConfig() *Config {
	return s.config
}
