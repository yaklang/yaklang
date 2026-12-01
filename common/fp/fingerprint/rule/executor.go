package rule

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
)

// 同一条 web 正则在每个目标上都会执行。编译结果按表达式复用，避免规则变多以后重复构建。
var compiledWebRegexps sync.Map

func compiledWebRegexp(pattern string) *regexp.Regexp {
	if cached, ok := compiledWebRegexps.Load(pattern); ok {
		return cached.(*regexp.Regexp)
	}
	re := regexp.MustCompile(pattern)
	actual, _ := compiledWebRegexps.LoadOrStore(pattern, re)
	return actual.(*regexp.Regexp)
}

type OpFlag string

const (
	OpInfo        OpFlag = "info"
	OpData        OpFlag = "data"
	OpExtractData OpFlag = "extract_data"
	OpPush        OpFlag = "push"
	OpOr          OpFlag = "or"
	OpAnd         OpFlag = "and"

	OpNot         OpFlag = "not"
	OpEqual       OpFlag = "equal"
	OpContains    OpFlag = "contains"
	OpRegexpMatch OpFlag = "regexp_match"
)

const (
	ConstProtocol = "protocol"
	ConstMd5      = "md5"
	ConstHeader   = "header"
	ConstHeaders  = "headers"
	ConstBody     = "body"
	ConstTitle    = "title"
	ConstServer   = "server"
	ConstBanner   = "banner"
	ConstPort     = "port"
	ConstPath     = "path"
)

type OpCode struct {
	Op   OpFlag
	data []any
}

type matchedResult struct {
	ok         bool
	RebuildCPE func(*schema.CPE)
}

type operandStack []any

func (s *operandStack) pop() any {
	if len(*s) == 0 {
		return nil
	}
	last := len(*s) - 1
	value := (*s)[last]
	*s = (*s)[:last]
	return value
}

func operandString(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return utils.InterfaceToString(value)
}

func Execute(getter func(path string) (*MatchResource, error), rule *FingerPrintRule) (*schema.CPE, error) {
	return execute(func(path string, field resourceField) (any, error) {
		resource, err := fetchMatchResource(getter, path)
		if err != nil {
			return nil, err
		}
		return extractResourceValue(resource, field, func() *httpResource {
			return parseHTTPResource(resource.Data)
		})
	}, rule)
}

func (e *Executor) Execute(rule *FingerPrintRule) (*schema.CPE, error) {
	return execute(e.value, rule)
}

func execute(getter func(string, resourceField) (any, error), rule *FingerPrintRule) (cpe *schema.CPE, err error) {
	defer func() {
		if e := recover(); e != nil {
			err = utils.Error(e)
		}
	}()
	codes := rule.ToOpCodes()
	var operands [8]any
	stack := operandStack(operands[:0])
	for i := 0; i < len(codes); i++ {
		code := codes[i]
		getValue := func(field resourceField) (any, error) {
			if len(code.data) == 0 {
				return nil, fmt.Errorf("no data")
			}
			webPath, ok := code.data[0].(string)
			if !ok {
				return nil, fmt.Errorf("invalid web path: %s", code.data[0])
			}
			return getter(webPath, field)
		}
		switch code.Op {
		case OpInfo:
			if v := stack.pop().(*matchedResult); v.ok {
				baseInfo := code.data[0].(*schema.CPE)
				if baseInfo == nil {
					return nil, fmt.Errorf("empty cpe info")
				}

				// Clone per match to avoid cross-rule/cross-target mutation and data races.
				infoCopy := *baseInfo
				info := &infoCopy
				if v.RebuildCPE != nil {
					v.RebuildCPE(info)
				}
				stack = append(stack, info)
			}
		case OpData:
			data, err := getValue(resourceField{kind: ConstBanner})
			if err != nil {
				return nil, err
			}
			stack = append(stack, data)
		case OpExtractData:
			kind, ok := code.data[1].(string)
			if !ok {
				return nil, fmt.Errorf("not support var: %v", code.data[1])
			}
			field := resourceField{kind: kind}
			if kind == "header_item" {
				field.header = code.data[2].(string)
			}
			value, err := getValue(field)
			if err != nil {
				return nil, err
			}
			stack = append(stack, value)
		case OpPush:
			stack = append(stack, code.data[0])
		case OpOr:
			if v := stack.pop().(*matchedResult); v.ok {
				i += code.data[0].(int) - 1
				stack = append(stack, v)
			}
		case OpAnd:
			if v := stack.pop().(*matchedResult); !v.ok {
				i += code.data[0].(int) - 1
				stack = append(stack, v)
			}
		case OpEqual:
			d1 := stack.pop()
			d2 := stack.pop()
			stack = append(stack, &matchedResult{ok: d1 == d2})
		case OpContains:
			needle := stack.pop()
			haystack := stack.pop()
			stack = append(stack, &matchedResult{ok: strings.Contains(operandString(haystack), operandString(needle))})
		case OpNot:
			res := stack.pop().(*matchedResult)
			res.ok = !res.ok
			stack = append(stack, res)
		case OpRegexpMatch:
			patternValue := stack.pop()
			var datas []string
			switch ret := stack.pop().(type) {
			case string:
				datas = []string{ret}
			case []string:
				datas = ret
			default:
				return nil, errors.New("invalid data type")
			}
			pattern := patternValue.(string)
			if pattern == "" {
				ok := false
				for _, data := range datas {
					if data != "" {
						ok = true
					}
				}
				stack = append(stack, &matchedResult{ok: ok})
				continue
			}
			re := compiledWebRegexp(pattern)
			matchOk := false
			var matchedData string
			for _, data := range datas {
				if data == "" {
					continue
				}
				matchOk = re.MatchString(data)
				if !matchOk {
					continue
				}
				matchedData = data
				break
			}
			if matchOk {
				if len(code.data) == 6 {
					stack = append(stack, &matchedResult{ok: true, RebuildCPE: func(info *schema.CPE) {
						res := re.FindAllStringSubmatch(matchedData, 1)
						getGroup := func(s *string, index int) {
							if index != 0 && len(res) > 0 && index < len(res[0]) {
								*s = res[0][index]
							}
						}
						getGroup(&info.Vendor, code.data[0].(int))
						getGroup(&info.Product, code.data[1].(int))
						getGroup(&info.Version, code.data[2].(int))
						getGroup(&info.Update, code.data[3].(int))
						getGroup(&info.Edition, code.data[4].(int))
						getGroup(&info.Language, code.data[5].(int))
					}})
				} else {
					stack = append(stack, &matchedResult{ok: true})
				}
			} else {
				stack = append(stack, &matchedResult{ok: false})
			}
		}
	}
	if len(stack) == 0 {
		return nil, nil
	}
	return stack.pop().(*schema.CPE), nil
}
