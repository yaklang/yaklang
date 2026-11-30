package rule

import (
	"fmt"
	"strings"
	"sync"

	"github.com/yaklang/yaklang/common/utils"
	"github.com/yaklang/yaklang/common/utils/lowhttp"
	"github.com/yaklang/yaklang/common/yak/yaklib/codec"
)

type resourceField struct {
	kind   string
	header string
}

type executionResource struct {
	once   sync.Once
	raw    *MatchResource
	err    error
	fields sync.Map
}

// Executor shares fetched responses and extracted fields among the rules for
// one match. Its getter must return responses that remain read-only during
// the match. It can be used by concurrent rule workers.
type Executor struct {
	getter    func(string) (*MatchResource, error)
	resources sync.Map
}

func NewExecutor(getter func(string) (*MatchResource, error)) *Executor {
	return &Executor{getter: getter}
}

func (e *Executor) load(path string) *executionResource {
	cached, ok := e.resources.Load(path)
	if !ok {
		cached, _ = e.resources.LoadOrStore(path, &executionResource{})
	}
	resource := cached.(*executionResource)
	// A failed fetch is also shared among all the rules for that path.
	resource.once.Do(func() {
		resource.raw, resource.err = e.getter(path)
	})
	return resource
}

// Resource returns the same response used to evaluate rules for this path.
func (e *Executor) Resource(path string) (*MatchResource, error) {
	resource := e.load(path)
	return resource.raw, resource.err
}

func (e *Executor) value(path string, field resourceField) (any, error) {
	resource := e.load(path)
	if resource.err != nil {
		return nil, resource.err
	}
	if cached, ok := resource.fields.Load(field); ok {
		return cached, nil
	}
	value, err := extractResourceValue(resource.raw, field)
	if err != nil {
		return nil, err
	}
	cached, _ := resource.fields.LoadOrStore(field, value)
	return cached, nil
}

func extractResourceValue(resource *MatchResource, field resourceField) (any, error) {
	data := resource.Data
	switch field.kind {
	case ConstPort:
		return resource.Port, nil
	case ConstPath:
		return resource.Path, nil
	case ConstProtocol:
		return resource.Protocol, nil
	case ConstMd5:
		_, body := lowhttp.SplitHTTPHeadersAndBodyFromPacket(data)
		return codec.Md5(body), nil
	case "header_item":
		var values []string
		lowhttp.SplitHTTPPacket(data, nil, nil, func(line string) string {
			if key, value := lowhttp.SplitHTTPHeader(line); key != "" && strings.Contains(strings.ToLower(key), field.header) {
				values = append(values, value)
			}
			return line
		})
		return values, nil
	case ConstHeader, ConstHeaders:
		header, _ := lowhttp.SplitHTTPHeadersAndBodyFromPacket(data)
		return header, nil
	case ConstBody:
		_, body := lowhttp.SplitHTTPHeadersAndBodyFromPacket(data)
		return string(body), nil
	case ConstTitle:
		_, body := lowhttp.SplitHTTPHeadersAndBodyFromPacket(data)
		return utils.ExtractTitleFromHTMLTitle(string(body), ""), nil
	case ConstServer:
		return lowhttp.GetHTTPPacketHeader(data, "server"), nil
	case ConstBanner:
		return string(data), nil
	default:
		return nil, fmt.Errorf("not support var: %v", field.kind)
	}
}
