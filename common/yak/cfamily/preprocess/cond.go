package preprocess

import (
	"strings"
	"unicode"
)

// ConditionalStack tracks active #if branches.
type ConditionalStack struct {
	frames    []condFrame
	uncertain bool
	env       *MacroEnvironment
	global    *MacroEnvironment
	defs      map[string]string
}

type condFrame struct {
	parentActive bool
	active       bool
	branchTaken  bool
	seenElse     bool
}

func NewConditionalStack(env *MacroEnvironment, defs map[string]string) *ConditionalStack {
	return NewConditionalStackWithGlobal(env, nil, defs)
}

func NewConditionalStackWithGlobal(env, global *MacroEnvironment, defs map[string]string) *ConditionalStack {
	cs := &ConditionalStack{
		env:    env,
		global: global,
		defs:   defs,
	}
	cs.frames = append(cs.frames, condFrame{parentActive: true, active: true})
	return cs
}

func (cs *ConditionalStack) Active() bool {
	if len(cs.frames) == 0 {
		return true
	}
	return cs.frames[len(cs.frames)-1].active
}

func (cs *ConditionalStack) HandleDirective(line string) (consumed bool, skipContent bool) {
	name := DirectiveName(line)
	if (name == "else" || name == "endif") && strings.TrimSpace(DirectiveRest(line)) != "" {
		cs.uncertain = true
	}
	switch name {
	case "if":
		expr := DirectiveRest(line)
		val := cs.evaluate(expr)
		cs.push(val)
		return true, true
	case "ifdef", "ifndef":
		rest := strings.TrimSpace(DirectiveRest(line))
		macro := ppFirstIdent(rest)
		if macro == "" || isDigit(macro[0]) || rest != macro {
			cs.uncertain = true
		}
		val := cs.isMacroDefined(macro)
		cs.push(val != (name == "ifndef"))
		return true, true
	case "elif":
		if len(cs.frames) <= 1 || cs.frames[len(cs.frames)-1].seenElse {
			cs.uncertain = true
			return true, true
		}
		top := &cs.frames[len(cs.frames)-1]
		// Keep the history of the entire chain, even after skipping an elif.
		if !top.parentActive || top.branchTaken {
			top.active = false
			return true, true
		}
		top.active = cs.evaluate(DirectiveRest(line))
		top.branchTaken = top.active
		return true, true
	case "else":
		if len(cs.frames) <= 1 || cs.frames[len(cs.frames)-1].seenElse {
			cs.uncertain = true
			return true, true
		}
		top := &cs.frames[len(cs.frames)-1]
		top.seenElse = true
		top.active = top.parentActive && !top.branchTaken
		top.branchTaken = true
		return true, true
	case "endif":
		if len(cs.frames) > 1 {
			cs.frames = cs.frames[:len(cs.frames)-1]
		} else {
			cs.uncertain = true
		}
		return true, true
	default:
		return false, false
	}
}

func (cs *ConditionalStack) push(active bool) {
	parentActive := cs.Active()
	cs.frames = append(cs.frames, condFrame{
		parentActive: parentActive,
		active:       parentActive && active,
		branchTaken:  parentActive && active,
	})
}

func (cs *ConditionalStack) isMacroDefined(name string) bool {
	if name == "" {
		return false
	}
	if _, ok := cs.defs[name]; ok {
		return true
	}
	if cs.env != nil && cs.env.IsDefined(name) {
		return true
	}
	if cs.global != nil && cs.global.IsDefined(name) {
		return true
	}
	return false
}

func ppFirstIdent(s string) string {
	s = strings.TrimSpace(s)
	i := 0
	for i < len(s) {
		r := rune(s[i])
		if r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) {
			i++
			continue
		}
		break
	}
	return s[:i]
}

func (cs *ConditionalStack) evaluate(expr string) bool {
	value, ok := evalCondition(expr, cs.env, cs.global, cs.defs)
	if !ok {
		cs.uncertain = true
	}
	return value
}
