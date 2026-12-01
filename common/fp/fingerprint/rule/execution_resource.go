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
	once     sync.Once
	raw      *MatchResource
	err      error
	httpOnce sync.Once
	http     *httpResource
	fields   sync.Map
}

type httpResource struct {
	header string
	body   []byte
	items  []httpHeaderItem
	server string
}

type httpHeaderItem struct {
	lowerName string
	value     string
}

func parseHTTPResource(data []byte) *httpResource {
	part := &httpResource{}
	var serverValues map[string]string
	// The body is an immutable view of the response owned by this match.
	part.header, part.body = lowhttp.SplitHTTPHeadersAndBodyFromPacketView(data, func(line string) {
		name, value := lowhttp.SplitHTTPHeader(line)
		if name == "" {
			return
		}
		part.items = append(part.items, httpHeaderItem{lowerName: strings.ToLower(name), value: value})
		if strings.EqualFold(name, "server") {
			if serverValues == nil {
				serverValues = make(map[string]string)
			}
			serverValues[name] = value
		}
	})
	// Keep the header lookup's exact-name preference and last value per name.
	if value, ok := serverValues["server"]; ok {
		part.server = value
	} else {
		for _, value := range serverValues {
			part.server = value
		}
	}
	return part
}

func (r *executionResource) parseHTTP() *httpResource {
	r.httpOnce.Do(func() {
		r.http = parseHTTPResource(r.raw.Data)
	})
	return r.http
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

func fetchMatchResource(getter func(string) (*MatchResource, error), path string) (resource *MatchResource, err error) {
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("fetch fingerprint resource %q: %w", path, utils.Error(value))
		}
		if resource == nil && err == nil {
			err = fmt.Errorf("fingerprint resource %q is empty", path)
		}
	}()
	return getter(path)
}

func (e *Executor) load(path string) *executionResource {
	cached, ok := e.resources.Load(path)
	if !ok {
		cached, _ = e.resources.LoadOrStore(path, &executionResource{})
	}
	resource := cached.(*executionResource)
	// A failed fetch is also shared among all the rules for that path.
	resource.once.Do(func() {
		resource.raw, resource.err = fetchMatchResource(e.getter, path)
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
	value, err := extractResourceValue(resource.raw, field, resource.parseHTTP)
	if err != nil {
		return nil, err
	}
	cached, _ := resource.fields.LoadOrStore(field, value)
	return cached, nil
}

func extractResourceValue(resource *MatchResource, field resourceField, parseHTTP func() *httpResource) (any, error) {
	data := resource.Data
	switch field.kind {
	case ConstPort:
		return resource.Port, nil
	case ConstPath:
		return resource.Path, nil
	case ConstProtocol:
		return resource.Protocol, nil
	case ConstMd5:
		return codec.Md5(parseHTTP().body), nil
	case "header_item":
		var values []string
		for _, item := range parseHTTP().items {
			if strings.Contains(item.lowerName, field.header) {
				values = append(values, item.value)
			}
		}
		return values, nil
	case ConstHeader, ConstHeaders:
		return parseHTTP().header, nil
	case ConstBody:
		return string(parseHTTP().body), nil
	case ConstTitle:
		return utils.ExtractTitleFromHTMLTitleBytes(parseHTTP().body, ""), nil
	case ConstServer:
		return parseHTTP().server, nil
	case ConstBanner:
		return string(data), nil
	default:
		return nil, fmt.Errorf("not support var: %v", field.kind)
	}
}
