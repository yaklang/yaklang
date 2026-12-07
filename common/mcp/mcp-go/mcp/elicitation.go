package mcp

const MethodElicitationCreate = "elicitation/create"
const YTrayBrowserHandoffMetadata = "com.yaklang/ytray-browser-handoff"
const YTrayDeferredHandoffMetadata = "com.yaklang/ytray-deferred-handoff"
const MethodYTrayHandoffComplete = "ytray/handoff/complete"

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
