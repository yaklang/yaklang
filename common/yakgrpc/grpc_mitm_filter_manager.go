//go:build !yakit_exclude

package yakgrpc

import (
	"encoding/json"
	"mime"
	"strings"

	"github.com/yaklang/yaklang/common/yak/httptpl"
	"github.com/yaklang/yaklang/common/yakgrpc/ypb"

	"github.com/yaklang/gorm"
	"github.com/yaklang/yaklang/common/log"
	"github.com/yaklang/yaklang/common/schema"
	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/yakgrpc/yakit"
)

type MITMFilterManager struct { // legacy
	db               *gorm.DB `json:"-"`
	IncludeHostnames []string `json:"includeHostnames"`
	ExcludeHostnames []string `json:"excludeHostnames"`

	IncludeSuffix []string `json:"includeSuffix"`
	ExcludeSuffix []string `json:"excludeSuffix"`

	IncludeUri []string `json:"includeUri"`
	ExcludeUri []string `json:"excludeUri"`

	ExcludeMethods []string `json:"excludeMethods"`
	ExcludeMIME    []string `json:"excludeMIME"`
}

func LegacyFilter2FilterMatcherData(m *MITMFilterManager) *ypb.MITMFilterData {
	var result = &ypb.MITMFilterData{}

	if len(m.IncludeHostnames) > 0 {
		result.IncludeHostnames = []*ypb.FilterDataItem{{
			MatcherType: httptpl.MATCHER_TYPE_GLOB,
			Group:       m.IncludeHostnames,
		}}
	}

	if len(m.ExcludeHostnames) > 0 {
		result.ExcludeHostnames = []*ypb.FilterDataItem{{
			MatcherType: httptpl.MATCHER_TYPE_GLOB,
			Group:       m.ExcludeHostnames,
		}}
	}

	if len(m.IncludeSuffix) > 0 {
		result.IncludeSuffix = []*ypb.FilterDataItem{{
			MatcherType: httptpl.MATCHER_TYPE_SUFFIX,
			Group:       m.IncludeSuffix,
		}}
	}

	if len(m.ExcludeSuffix) > 0 {
		result.ExcludeSuffix = []*ypb.FilterDataItem{{
			MatcherType: httptpl.MATCHER_TYPE_SUFFIX,
			Group:       m.ExcludeSuffix,
		}}
	}

	if len(m.IncludeUri) > 0 {
		result.IncludeUri = []*ypb.FilterDataItem{{
			MatcherType: httptpl.MATCHER_TYPE_GLOB,
			Group:       m.IncludeUri,
		}}
	}

	if len(m.ExcludeUri) > 0 {
		result.ExcludeUri = []*ypb.FilterDataItem{{
			MatcherType: httptpl.MATCHER_TYPE_GLOB,
			Group:       m.ExcludeUri,
		}}
	}

	if len(m.ExcludeMethods) > 0 {
		result.ExcludeMethods = []*ypb.FilterDataItem{{
			MatcherType: httptpl.MATCHER_TYPE_GLOB,
			Group:       m.ExcludeMethods,
		}}
	}

	if len(m.ExcludeMIME) > 0 {
		result.ExcludeMIME = []*ypb.FilterDataItem{{
			MatcherType: httptpl.MATCHER_TYPE_MIME,
			Group:       m.ExcludeMIME,
		}}
	}
	return result
}

type FilterMatcher struct {
	IncludeSuffixMatcher *httptpl.YakMatcher
	ExcludeSuffixMatcher *httptpl.YakMatcher

	IncludeHostnamesMatcher *httptpl.YakMatcher
	ExcludeHostnamesMatcher *httptpl.YakMatcher

	IncludeUriMatcher *httptpl.YakMatcher
	ExcludeUriMatcher *httptpl.YakMatcher

	ExcludeMethodsMatcher *httptpl.YakMatcher
	ExcludeMIMEMatcher    *httptpl.YakMatcher

	IncludePortsMatcher *PortMatcher
	ExcludePortsMatcher *PortMatcher
}

type MITMFilter struct {
	db      *gorm.DB
	Data    *ypb.MITMFilterData
	Filters *FilterMatcher
}

func NewMITMFilter(data *ypb.MITMFilterData) *MITMFilter {
	m := &MITMFilter{}
	m.Update(data)
	return m
}

func (m *MITMFilter) updateMatcher() {
	if m.Data == nil {
		m.Filters = nil
		return
	}
	m.Filters = &FilterMatcher{}
	m.Filters.ExcludeSuffixMatcher = FilterDataToMatchers(m.Data.ExcludeSuffix, true) // 支持逗号/分号/换行分隔多值
	m.Filters.IncludeSuffixMatcher = FilterDataToMatchers(m.Data.IncludeSuffix, true)

	m.Filters.ExcludeHostnamesMatcher = FilterDataToMatchers(m.Data.ExcludeHostnames, true)
	m.Filters.IncludeHostnamesMatcher = FilterDataToMatchers(m.Data.IncludeHostnames, true)

	// URI 规则同时保留用户原文，并把绝对 URL 展开成 path。
	// 快捷过滤会把完整 URL 写进「排除 URL 路径」，但 IsPassed 默认只拿 path 匹配。
	m.Filters.ExcludeUriMatcher = FilterDataToMatchers(expandURIFilterData(m.Data.ExcludeUri), true)
	m.Filters.IncludeUriMatcher = FilterDataToMatchers(expandURIFilterData(m.Data.IncludeUri), true)

	m.Filters.ExcludeMethodsMatcher = FilterDataToMatchers(m.Data.ExcludeMethods, true)
	m.Filters.ExcludeMIMEMatcher = FilterDataToMatchers(m.Data.ExcludeMIME, true)

	m.Filters.IncludePortsMatcher = NewPortMatcher(m.Data.IncludePorts)
	m.Filters.ExcludePortsMatcher = NewPortMatcher(m.Data.ExcludePorts)
}

func (m *MITMFilter) Recover() {
	m.Update(defaultMITMFilterData)
	err := m.SaveToDb(yakit.MITMFilterKeyRecords)
	if err != nil {
		log.Errorf("recover mitm filter failed: %s", err)
	}
}

func (m *MITMFilter) RecoverHijackFIlter() {
	m.Update(nil)
	err := m.SaveToDb(yakit.MITMHijackFilterKeyRecords)
	if err != nil {
		log.Errorf("recover mitm hijack filter failed: %s", err)
	}
}

func (m *MITMFilter) Update(data *ypb.MITMFilterData) {
	m.Data = data
	m.updateMatcher()
}

// expandGroupByDelimiter 将 Group 中以逗号/分号/换行分隔的字符串展开为多个独立项，
// 便于一条规则内支持多值输入（与前端「逗号、分号或换行分隔」提示一致）。
//
// 注意：逗号在 glob 花括号语法 {a,b} 中是「或」逻辑操作符，直接按逗号拆分会
// 破坏 *.{js,css} 这类合法 glob 模式。因此拆分时会跳过位于 {...} 内部的逗号，
// 仅在花括号层级为 0 时才将各分隔符视为分隔符。分号和换行在任何 matcher 中
// 都没有逻辑含义，但为保持 {...} 语法完整性，花括号内部的分隔符一律不拆分。
func expandGroupByDelimiter(group []string) []string {
	var result []string
	for _, s := range group {
		for _, part := range splitMultiValue(s) {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				result = append(result, trimmed)
			}
		}
	}
	return result
}

// splitMultiValue 按「逗号 / 分号 / 换行（含 CRLF）」拆分字符串。
// 位于 glob 花括号 {...} 内部的分隔符不拆分，以保留 {a,b} 等语法完整性。
func splitMultiValue(s string) []string {
	if !strings.ContainsAny(s, ",;\n\r") {
		return []string{s}
	}
	var parts []string
	braceDepth := 0
	start := 0
	for i, r := range s {
		switch r {
		case '{':
			braceDepth++
		case '}':
			if braceDepth > 0 {
				braceDepth--
			}
		case ',', ';', '\n', '\r':
			if braceDepth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, s[start:])
	return parts
}

// expandURIFilterData copies URI filter items and appends the path of any
// absolute http(s) URL. Stored filter data is left unchanged so the UI still
// shows the original URL the user added.
func expandURIFilterData(data []*ypb.FilterDataItem) []*ypb.FilterDataItem {
	if len(data) == 0 {
		return data
	}
	result := make([]*ypb.FilterDataItem, 0, len(data))
	for _, datum := range data {
		if datum == nil {
			continue
		}
		result = append(result, &ypb.FilterDataItem{
			MatcherType: datum.MatcherType,
			Group:       expandURIFilterGroup(expandGroupByDelimiter(datum.Group)),
			RuleName:    datum.RuleName,
		})
	}
	return result
}

func expandURIFilterGroup(group []string) []string {
	if len(group) == 0 {
		return group
	}
	result := make([]string, 0, len(group)*2)
	seen := make(map[string]struct{}, len(group)*2)
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		if _, ok := seen[s]; ok {
			return
		}
		seen[s] = struct{}{}
		result = append(result, s)
	}
	for _, s := range group {
		add(s)
		if path := utils.ExtractRawPath(s); path != "" && path != s {
			add(path)
		}
	}
	return result
}

func FilterDataToMatchers(data []*ypb.FilterDataItem, expandCommaSeparated ...bool) *httptpl.YakMatcher {
	doExpand := len(expandCommaSeparated) > 0 && expandCommaSeparated[0]
	var matchers []*httptpl.YakMatcher
	for _, datum := range data {
		group := datum.Group
		if doExpand {
			group = expandGroupByDelimiter(group)
		}
		matcher := &httptpl.YakMatcher{
			MatcherType: datum.MatcherType,
			Group:       group,
		}
		matcher.PrecompileStaticGlobRules()
		matchers = append(matchers, matcher)
	}
	if len(matchers) == 0 {
		return nil
	}
	return &httptpl.YakMatcher{
		SubMatchers:         matchers,
		SubMatcherCondition: "or",
	}
}

var (
	defaultExcludeHostnames = []string{"google.com", "*gstatic.com", "*bdstatic.com", "*google*.com"}
	defaultExcludeSuffix    = []string{
		".css",
		".jpg", ".jpeg", ".png",
		".mp3", ".mp4", ".ico", ".bmp",
		".flv", ".aac", ".ogg", "avi",
		".svg", ".gif", ".woff", ".woff2",
		".doc", ".docx", ".pptx",
		".ppt", ".pdf",
	}
)

var (
	defaultExcludeMethods = []string{"OPTIONS", "CONNECT"}
	defaultExcludeMIME    = []string{
		"image/*",
		"audio/*", "video/*", // "*octet-stream*",
		"application/ogg", "application/pdf", "application/msword",
		"application/x-ppt", "video/avi", "application/x-ico",
		"*zip",
	}
)

func fixSuffix(suf string) string {
	if strings.HasPrefix(suf, ".") {
		return suf
	} else {
		return "." + suf
	}
}

var defaultMITMFilterData = &ypb.MITMFilterData{
	ExcludeMethods: []*ypb.FilterDataItem{{
		MatcherType: httptpl.MATCHER_TYPE_GLOB,
		Group:       defaultExcludeMethods,
	}},
	ExcludeSuffix: []*ypb.FilterDataItem{{
		MatcherType: httptpl.MATCHER_TYPE_SUFFIX,
		Group:       defaultExcludeSuffix,
	}},
	ExcludeHostnames: []*ypb.FilterDataItem{{
		MatcherType: httptpl.MATCHER_TYPE_GLOB,
		Group:       defaultExcludeHostnames,
	}},
	ExcludeMIME: []*ypb.FilterDataItem{{
		MatcherType: httptpl.MATCHER_TYPE_MIME,
		Group:       defaultExcludeMIME,
	}},
	FilterBundledStaticJS: true,
}

const filterBundledStaticJSJSONField = "FilterBundledStaticJS"

// unmarshalMITMFilterData keeps the historical default for static JS filtering.
// Older persisted filter records do not contain FilterBundledStaticJS, so the
// missing field must mean true rather than proto3's zero value (false).
func unmarshalMITMFilterData(serializedFilter string) (*ypb.MITMFilterData, error) {
	var filterData ypb.MITMFilterData
	if err := json.Unmarshal([]byte(serializedFilter), &filterData); err != nil {
		return nil, err
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(serializedFilter), &fields); err != nil {
		return nil, err
	}
	if _, ok := fields[filterBundledStaticJSJSONField]; !ok {
		if _, ok = fields["filterBundledStaticJS"]; !ok {
			filterData.FilterBundledStaticJS = true
		}
	}
	return &filterData, nil
}

// marshalMITMFilterData always persists the boolean field, including false.
// This lets future loads distinguish an explicit user choice from a legacy
// record where the field was absent.
func marshalMITMFilterData(data *ypb.MITMFilterData) ([]byte, error) {
	if data == nil {
		return json.Marshal(nil)
	}

	result, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	var fields map[string]any
	if err := json.Unmarshal(result, &fields); err != nil {
		return nil, err
	}
	fields[filterBundledStaticJSJSONField] = data.GetFilterBundledStaticJS()
	return json.Marshal(fields)
}

func getInitFilterManager(db *gorm.DB, key string) (*MITMFilter, error) {
	if db == nil {
		return nil, utils.Error("no database")
	}
	serializedFilter := ""
	if db.HasTable(&schema.ProjectGeneralStorage{}) {
		serializedFilter = yakit.GetProjectKey(db, key)
	} else {
		serializedFilter = yakit.GetKey(db, key)
	}

	filterData, err := unmarshalMITMFilterData(serializedFilter)
	if err != nil {
		// legacy
		var manager MITMFilterManager
		err = json.Unmarshal([]byte(serializedFilter), &manager)
		if err != nil {
			return nil, err
		}
		data := LegacyFilter2FilterMatcherData(&manager)
		data.FilterBundledStaticJS = true
		return NewMITMFilter(data), nil
	}
	return NewMITMFilter(filterData), nil
}

func GetMITMFilterManager(projectDB, profileDB *gorm.DB) *MITMFilter {
	// project first
	for _, db := range []*gorm.DB{projectDB, profileDB} {
		result, err := getInitFilterManager(db, yakit.MITMFilterKeyRecords)
		if err != nil || result == nil {
			continue
		}
		result.db = db
		return result
	}
	filter := NewMITMFilter(defaultMITMFilterData)
	filter.db = projectDB
	return filter
}

func GetMITMHijackFilterManager(projectDB *gorm.DB) *MITMFilter {
	filter, _ := getInitFilterManager(projectDB, yakit.MITMHijackFilterKeyRecords)
	if filter != nil {
		return filter
	}
	filter = NewMITMFilter(nil)
	filter.db = projectDB
	return filter
}

func (m *MITMFilter) IsEmpty() bool {
	if m == nil {
		return true
	}
	data := m.Data
	if data != nil { // legacy
		return len(data.ExcludeMIME) <= 0 && len(data.ExcludeMethods) <= 0 &&
			len(data.ExcludeSuffix) <= 0 && len(data.ExcludeHostnames) <= 0 &&
			len(data.IncludeHostnames) <= 0 && len(data.IncludeSuffix) <= 0 &&
			len(data.ExcludeUri) <= 0 && len(data.IncludeUri) <= 0 &&
			len(data.IncludePorts) <= 0 && len(data.ExcludePorts) <= 0
	}
	matcher := m.Filters
	if matcher != nil {
		return matcher.ExcludeHostnamesMatcher == nil && matcher.ExcludeSuffixMatcher == nil &&
			matcher.ExcludeMethodsMatcher == nil && matcher.ExcludeMIMEMatcher == nil &&
			matcher.IncludeHostnamesMatcher == nil && matcher.IncludeSuffixMatcher == nil &&
			matcher.ExcludeUriMatcher == nil && matcher.IncludeUriMatcher == nil &&
			matcher.IncludePortsMatcher == nil && matcher.ExcludePortsMatcher == nil
	}
	return true
}

func (m *MITMFilter) Save(keys ...string) {
	//if m.IsEmpty() { // if filter is empty ,recover to default
	//	m.Update(defaultMITMFilterData)
	//}
	if err := m.SaveToDb(keys...); err != nil {
		log.Errorf("save mitm filter failed: %s", err)
	}
	return
}

func (m *MITMFilter) SaveToDb(keys ...string) error {
	key := yakit.MITMFilterKeyRecords
	if len(keys) > 0 {
		key = keys[0]
	}

	db := m.db
	if db == nil {
		return utils.Error("mitm filter not set db")
	}

	result, err := marshalMITMFilterData(m.Data)
	if err != nil {
		return err
	}
	// project first
	if db.HasTable(&schema.ProjectGeneralStorage{}) {
		err = yakit.SetProjectKey(db, key, string(result))
	} else {
		err = yakit.SetKey(db, key, string(result))
	}
	return err
}

func _FilterCheck(include *httptpl.YakMatcher, exclude *httptpl.YakMatcher, raw string) bool {
	return _FilterCheckAny(include, exclude, raw)
}

// _FilterCheckAny treats exclude as "match any candidate" and include as
// "match any candidate". This lets URI filters accept either the raw path
// or the full URL that the quick-filter feature writes into ExcludeUri.
func _FilterCheckAny(include *httptpl.YakMatcher, exclude *httptpl.YakMatcher, raws ...string) bool {
	seen := make(map[string]struct{}, len(raws))
	uniq := make([]string, 0, len(raws))
	for _, raw := range raws {
		if _, ok := seen[raw]; ok {
			continue
		}
		seen[raw] = struct{}{}
		uniq = append(uniq, raw)
	}
	if len(uniq) == 0 {
		uniq = []string{""}
	}

	if exclude != nil {
		for _, raw := range uniq {
			excludeRes, err := exclude.ExecuteRaw([]byte(raw), nil)
			if err != nil {
				log.Errorf("filter exlude execute matcher failed: %s", err)
				return false
			} else if excludeRes {
				return false
			}
		}
	}

	if include == nil {
		return true
	}

	for _, raw := range uniq {
		includeRes, err := include.ExecuteRaw([]byte(raw), nil)
		if err != nil {
			log.Errorf("filter include execute matcher failed: %s", err)
			return false
		}
		if includeRes {
			return true
		}
	}
	return false
}

func (m *MITMFilter) IsMIMEPassed(ct string) bool {
	parsed, _, _ := mime.ParseMediaType(ct)
	if parsed != "" {
		ct = parsed
	}
	if m.Filters == nil {
		return true
	}
	return _FilterCheck(nil, m.Filters.ExcludeMIMEMatcher, ct)
}

// IsPassed return true if passed, false if filtered out
func (m *MITMFilter) IsPassed(method string, hostport, urlStr string, ext string) bool {
	var passed bool
	matcher := m.Filters
	if matcher == nil {
		return true
	}

	passed = _FilterCheck(nil, matcher.ExcludeMethodsMatcher, method)
	if !passed {
		log.Debugf("[%v] url: %s is filtered via method", method, truncate(urlStr))
		return false
	}

	passed = _FilterCheck(matcher.IncludeSuffixMatcher, matcher.ExcludeSuffixMatcher, ext)
	if !passed {
		log.Debugf("url: %v is filtered via suffix(%v)", truncate(urlStr), ext)
		return false
	}

	host := extractHost(hostport)

	// 主机名同时按 host 与 host:port 匹配：
	// - 填 example.com 可匹配任意端口上的 example.com:8080
	// - 填 example.com:8080 或 example.com:* 仍保持兼容
	passed = _FilterCheckAny(matcher.IncludeHostnamesMatcher, matcher.ExcludeHostnamesMatcher, host, hostport)
	if !passed {
		log.Debugf("url: %s is filtered via hostnames(%v)", truncate(urlStr), hostport)
		return false
	}

	if matcher.ExcludePortsMatcher != nil || matcher.IncludePortsMatcher != nil {
		port := extractPort(hostport, urlStr)
		if matcher.ExcludePortsMatcher != nil && matcher.ExcludePortsMatcher.Match(port) {
			log.Debugf("url: %s is filtered via exclude port(%v)", truncate(urlStr), port)
			return false
		}
		if matcher.IncludePortsMatcher != nil && !matcher.IncludePortsMatcher.Match(port) {
			log.Debugf("url: %s is filtered via include port(%v)", truncate(urlStr), port)
			return false
		}
	}

	passed = _FilterCheckAny(matcher.IncludeUriMatcher, matcher.ExcludeUriMatcher, utils.ExtractRawPath(urlStr), urlStr)
	if !passed {
		log.Debugf("url: %s is filtered via uri(url)", truncate(urlStr))
		return false
	}
	return true
}
