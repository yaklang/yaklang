package lib

import (
	"fmt"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yak/antlr4nasl/executor/nasl_type"
	"math"
	"net"
	"strings"
	"time"
)

//	libs := map[string][]*yakvm.Code{
//		""
//	}
type ExitSignal struct {
	Flag interface{}
}

func convertBoolToInt(b bool) int {
	if b {
		return 1
	} else {
		return 0
	}
}

var NaslBuildInNativeMethod = map[string]interface{}{
	"get_array_elem": func(icaller interface{}, index interface{}) interface{} {
		switch caller := icaller.(type) {
		case *nasl_type.NaslArray: // array类型
			if caller == nil {
				panic("iterableValue.Value is nil")
			}
			if index == nil {
				return nil
				//panic("call get_array_elem error: index is nil")
			}
			i, ok := index.(int)
			if ok {
				return caller.GetElementByNum(i)
			}
			stringIndex, ok := index.(string)
			if ok {
				val, ok := caller.Hash_elt[stringIndex]
				if ok {
					return val
				} else {
					return nil
				}
			}
			panic("arg must be int or string")
		case string, []byte: // data类型
			data := utils.InterfaceToBytes(caller)
			if index == nil {
				panic("index is nil")
			}
			i, ok := index.(int)
			if ok {
				if i >= len(data) {
					return nil
				}
				if _, ok := icaller.(string); ok {
					return string(data[i])
				}
				return data[i]
			}
			panic("arg must be int")
		case nil:
			return nil
		default:
			panic("not support caller type")
		}

	},
	"sleep": func(n int) {
		time.Sleep(time.Duration(n) * time.Second)
	},
	"toupper": func(s string) string {
		return strings.ToUpper(s)
	},
	"keys": func(v map[string]interface{}) []string {
		var keys []string
		for k := range v {
			keys = append(keys, k)
		}
		return keys
	},
	"get_host_ip": func() string {
		return ""
	},
	"string": func(i interface{}) string {
		return utils.InterfaceToString(i)
	},
	"display": func(i ...interface{}) {
		s := ""
		for _, i2 := range i {
			s += utils.InterfaceToString(i2)
		}
		println(s)
	},

	"isnull": func(i interface{}) int {
		return convertBoolToInt(i == nil)
	},
	"__split": func(s string, sep string, keep bool) []string {
		return strings.Split(s, sep)
	},
	"reEqual": func(s1, s2 interface{}) int { // 内置=~运算符号
		return convertBoolToInt(utils.MatchAllOfRegexp(utils.InterfaceToString(s1), utils.InterfaceToString(s2)))
	},
	"strIn": func(s1, s2 string) int { // 内置><运算符号
		return convertBoolToInt(strings.Contains(s1, s2))
	},
	"RightShiftLogical": func(s1, s2 int32) uint32 { // 内置>>>运算符号
		return uint32(s1) >> s2
	},
	"LeftShiftLogical": func(s1, s2 int32) uint32 { // 内置<<<运算符号
		return uint32(s1) << s2
	},
	"BitNot": func(a int64) int64 { // 内置>>>运算符号
		return ^a
	},
	"__NewIterator": NewIterator, // ForEach
	// __NextIterator advances a NASL foreach iterator through its Go interface
	// (see visitors/iteration_statement.go). Calling Next through the interface
	// makes the linker keep the concrete Next methods without any allowlist
	// entry: the whole NASL engine is absent from the yak-slim (irify_exclude)
	// build, so a keep rule for these types could never be reachable there.
	"__NextIterator": func(i IteratorInterface) (interface{}, bool) { return i.Next() },
	"__pow": func(a, b float64) float64 {
		return math.Pow(a, b)
	},
	"chomp": func(s string) string {
		return strings.TrimRight(s, "\n")
	},
	"close": func(conn net.Conn) {
		if err := conn.Close(); err != nil {
			log.Errorf("close conn error: %v", err)
		}
	},
	"debug_print": func(items ...interface{}) {
		fmt.Print(items...)
	},
	"stridx": func(s1, s2 string) int {
		return strings.Index(s1, s2)
	},
	"tolower": func(s string) string {
		return strings.ToLower(s)
	},
}
