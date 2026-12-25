package mcp

import "errors"

const MethodElicitationCreate = "elicitation/create"

var ErrInvalidElicitationSchema = errors.New("unsupported or invalid elicitation schema")

var ErrElicitationLimit = errors.New("tool question limit reached")

type ElicitationCapabilities struct {
	Form *struct{} `json:"form,omitempty"`
}

type FormElicitationRequest struct {
	Mode            string         `json:"mode,omitempty"`
	Message         string         `json:"message"`
	RequestedSchema map[string]any `json:"requestedSchema"`
	Meta            map[string]any `json:"_meta,omitempty"`
}

type FormElicitationResult struct {
	Action  string         `json:"action"`
	Content map[string]any `json:"content,omitempty"`
}
