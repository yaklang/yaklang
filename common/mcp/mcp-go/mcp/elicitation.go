package mcp

const MethodElicitationCreate = "elicitation/create"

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
