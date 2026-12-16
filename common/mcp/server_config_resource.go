package mcp

import (
	"context"
	"maps"
	"net/url"

	"github.com/samber/lo"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/mcp"
	"github.com/yaklang/yaklang/common/mcp/mcp-go/server"
)

type toolSetGuide struct {
	title, description string
	render             func(ServerMode, map[string]bool) string
}

// WithToolSetGuide publishes Markdown for the tools actually exposed by a
// server. The guide follows tool selection, without a separate resource flag.
func WithToolSetGuide(title, description string, render func(ServerMode, map[string]bool) string) ToolSetOption {
	return func(set *ToolSet) {
		set.guide = &toolSetGuide{title: title, description: description, render: render}
	}
}

// Register after overrides, including dynamic scripts. Each handler captures
// only the server mode and the enabled members of its own set.
func (cfg *MCPServerConfig) registerToolSetGuides(s *MCPServer, tools map[string]*ToolWithHandler) {
	mode := cfg.mode
	hasGuides := false
	for name, set := range cfg.toolSets {
		guide := set.guide
		if guide == nil {
			continue
		}
		active := make(map[string]bool)
		for tool, member := range set.Tools {
			if tools[tool] == member {
				active[tool] = true
			}
		}
		if len(active) == 0 {
			continue
		}
		uri := "yaklang://docs/toolsets/" + url.PathEscape(name) + ".md"
		resource := mcp.NewResource(uri, guide.title,
			mcp.WithResourceDescription(guide.description), mcp.WithMIMEType("text/markdown"))
		s.server.AddResource(resource, func(context.Context, mcp.ReadResourceRequest) ([]any, error) {
			return []any{mcp.TextResourceContents{
				ResourceContents: mcp.ResourceContents{URI: uri, MIMEType: resource.MIMEType},
				Text:             guide.render(mode, active),
			}}, nil
		})
		hasGuides = true
	}
	if hasGuides {
		s.server.SetInstructions("Find Markdown guides for enabled tools with resources/list and read the relevant URI with resources/read.")
	}
}

type ResourceWithHandler struct {
	resource         *mcp.Resource
	resourceTemplate *mcp.ResourceTemplate
	handler          ResourceHandlerWrapperFunc
}

var (
	globalResources    = make(map[string]*ResourceWithHandler, 0)
	globalResourceSets = make(map[string]*ResourceSet, 0)
)

type ResourceSet struct {
	Resources map[string]*ResourceWithHandler
}

type ResourceSetOption func(*ResourceSet)
type ResourceHandlerWrapperFunc func(*MCPServer) server.ResourceHandlerFunc

func WithResource(resource *mcp.Resource, handler ResourceHandlerWrapperFunc) ResourceSetOption {
	return func(b *ResourceSet) {
		b.Resources[resource.Name] = &ResourceWithHandler{
			resource: resource,
			handler:  handler,
		}
	}
}

func WithResourceTemplate(resource *mcp.ResourceTemplate, handler ResourceHandlerWrapperFunc) ResourceSetOption {
	return func(b *ResourceSet) {
		b.Resources[resource.Name] = &ResourceWithHandler{
			resourceTemplate: resource,
			handler:          handler,
		}
	}
}

func AddGlobalResourceSet(setName string, opts ...ResourceSetOption) {
	b := &ResourceSet{
		Resources: make(map[string]*ResourceWithHandler),
	}
	for _, opt := range opts {
		opt(b)
	}

	globalResourceSets[setName] = b
	maps.Copy(globalResources, b.Resources)
}

func GlobalResourceSetList() []string {
	return lo.Keys(globalResourceSets)
}
