package utils

import (
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/yaklang/yaklang/common/log"
)

const maxCompiledRegexpCacheSize = 4096

type compiledRegexpEntry struct {
	re  *regexp.Regexp
	err error
}

var compiledRegexpCache sync.Map
var compiledRegexpCacheSize atomic.Int64

// getCompiledRegexp caches compiled expressions used by repeated request
// filtering. The cache is bounded so user-controlled filter inputs cannot grow
// memory without limit.
func getCompiledRegexp(pattern string) (*regexp.Regexp, error) {
	if v, ok := compiledRegexpCache.Load(pattern); ok {
		entry := v.(compiledRegexpEntry)
		return entry.re, entry.err
	}
	re, err := regexp.Compile(pattern)
	if compiledRegexpCacheSize.Load() >= maxCompiledRegexpCacheSize {
		return re, err
	}
	entry := compiledRegexpEntry{re: re, err: err}
	actual, loaded := compiledRegexpCache.LoadOrStore(pattern, entry)
	if !loaded {
		compiledRegexpCacheSize.Add(1)
	}
	actualEntry := actual.(compiledRegexpEntry)
	return actualEntry.re, actualEntry.err
}

func IncludeExcludeChecker(includes, excludes []string, target string) (passed bool) {
	excludes = StringArrayFilterEmpty(excludes)
	includes = StringArrayFilterEmpty(includes)

	for _, exclude := range excludes {
		if match, err := getCompiledRegexp(exclude); err == nil && match.MatchString(target) {
			return false
		}
		if StringGlobContains(exclude, target) {
			return false
		}
		if exclude == target {
			return false
		}
	}

	if includes == nil {
		return true
	}

	for _, include := range includes {
		if match, err := getCompiledRegexp(include); err == nil && match.MatchString(target) {
			return true
		}
		if StringGlobContains(include, target) {
			return true
		}
		if include == target {
			return true
		}
	}

	return false
}

type (
	httpPacketFilterCondType string
	httpFilterAction         string
)

const (
	httpFilter_RequestPath    httpPacketFilterCondType = "path"
	httpFilter_RequestHeader  httpPacketFilterCondType = "req-header"
	httpFilter_ResponseHeader httpPacketFilterCondType = "rsp-header"
	httpFilter_RequestRaw     httpPacketFilterCondType = "req-raw"
	httpFilter_ResponseRaw    httpPacketFilterCondType = "rsp-raw"

	httpFilterAction_Reject httpFilterAction = "reject"
	httpFilterAction_Allow  httpFilterAction = "allow"
)

type httpPacketFilterCondition struct {
	Type   httpPacketFilterCondType
	Op1    string
	Op2    string
	Action httpFilterAction
	regex  *regexp.Regexp
}

func (h *httpPacketFilterCondition) Name() string {
	if h.Op2 == "" {
		return fmt.Sprintf("[%v]-[OP:%v]-[%v]", h.Type, h.Op1, h.Action)
	}
	return fmt.Sprintf("[%v]-[OP1:(%v)|OP2:(%v)]-[%v]", h.Type, h.Op1, h.Op2, h.Action)
}

func (h *httpPacketFilterCondition) IsAllowed(req *http.Request, rsp *http.Response) bool {
	var matched bool

	if req != nil {
		switch h.Type {
		case httpFilter_RequestPath:
			if h.regex != nil {
				matched = h.regex.MatchString(req.RequestURI)
			}
		case httpFilter_RequestRaw:
			raw, _ := DumpHTTPRequest(req, true)
			if h.regex != nil {
				matched = h.regex.Match(raw)
			}
		case httpFilter_RequestHeader:
			if h.regex != nil {
				matched = h.regex.MatchString(req.Header.Get(h.Op1))
			}
		}
	}

	if rsp != nil {
		switch h.Type {
		case httpFilter_ResponseHeader:
			if h.regex != nil {
				matched = h.regex.MatchString(rsp.Header.Get(h.Op1))
			}
		case httpFilter_ResponseRaw:
			raw, _ := DumpHTTPResponse(rsp, true)
			if h.regex != nil {
				matched = h.regex.Match(raw)
			}
		}
	}

	switch h.Action {
	case httpFilterAction_Allow:
		return matched
	case httpFilterAction_Reject:
		return !matched
	default:
		return matched
	}
}

type HTTPPacketFilter struct {
	conds *sync.Map // map[string]*httpPacketFilterCondition
}

func (h *HTTPPacketFilter) Hash() string {
	a := h.Conditions()
	sort.Strings(a)
	return strings.Join(a, "|")
}

func NewHTTPPacketFilter() *HTTPPacketFilter {
	return &HTTPPacketFilter{conds: new(sync.Map)}
}

func (h *HTTPPacketFilter) IsAllowed(req *http.Request, rsp *http.Response) bool {
	result := true
	h.conds.Range(func(key, value interface{}) bool {
		if value.(*httpPacketFilterCondition).IsAllowed(req, rsp) {
			return true
		} else {
			result = false
			return false
		}
	})
	return result
}

func (h *HTTPPacketFilter) addFilter(t httpPacketFilterCondType, op1, op2 string, action httpFilterAction) {
	pattern := op1
	if t == httpFilter_RequestHeader || t == httpFilter_ResponseHeader {
		pattern = op2
	}
	cond := &httpPacketFilterCondition{
		Type:   t,
		Op1:    op1,
		Op2:    op2,
		Action: action,
	}
	if re, err := regexp.Compile(pattern); err != nil {
		log.Errorf("compile http filter regexp[%v] failed: pattern: %v, err: %v", t, pattern, err)
	} else {
		cond.regex = re
	}
	h.conds.Store(cond.Name(), cond)
}

func (j *HTTPPacketFilter) SetAllowForRequestPath(regexp string) {
	j.addFilter(httpFilter_RequestPath, regexp, "", httpFilterAction_Allow)
}

func (j *HTTPPacketFilter) SetAllowForRequestHeader(header, regexp string) {
	j.addFilter(httpFilter_RequestHeader, header, regexp, httpFilterAction_Allow)
}

func (j *HTTPPacketFilter) SetAllowForRequestRaw(regexp string) {
	j.addFilter(httpFilter_RequestRaw, regexp, "", httpFilterAction_Allow)
}

func (j *HTTPPacketFilter) SetAllowForResponseHeader(header, regexp string) {
	j.addFilter(httpFilter_ResponseHeader, header, regexp, httpFilterAction_Allow)
}

func (j *HTTPPacketFilter) SetAllowForResponseRaw(regexp string) {
	j.addFilter(httpFilter_ResponseRaw, regexp, "", httpFilterAction_Allow)
}

func (j *HTTPPacketFilter) SetRejectForRequestPath(regexp string) {
	j.addFilter(httpFilter_RequestPath, regexp, "", httpFilterAction_Reject)
}

func (j *HTTPPacketFilter) SetRejectForRequestHeader(header, regexp string) {
	j.addFilter(httpFilter_RequestHeader, header, regexp, httpFilterAction_Reject)
}

func (j *HTTPPacketFilter) SetRejectForRequestRaw(regexp string) {
	j.addFilter(httpFilter_RequestRaw, regexp, "", httpFilterAction_Reject)
}

func (j *HTTPPacketFilter) SetRejectForResponseHeader(header, regexp string) {
	j.addFilter(httpFilter_ResponseHeader, header, regexp, httpFilterAction_Reject)
}

func (j *HTTPPacketFilter) SetRejectForResponseRaw(regexp string) {
	j.addFilter(httpFilter_ResponseRaw, regexp, "", httpFilterAction_Reject)
}

func (j *HTTPPacketFilter) Conditions() []string {
	var conds []string
	j.conds.Range(func(key, value interface{}) bool {
		conds = append(conds, key.(string))
		return true
	})
	return conds
}

func (i *HTTPPacketFilter) Remove(name string) {
	i.conds.Delete(name)
}
