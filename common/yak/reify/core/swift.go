package core

// SwiftReport is the compiler-owned Swift ABI metadata recovered from Mach-O
// __swift5_* sections. It is attached to LanguageReport so consumers read Swift
// facts through the language layer.
type SwiftReport struct {
	Modules      []string           `json:"modules,omitempty"`
	Types        []SwiftType        `json:"types,omitempty"`
	Protocols    []SwiftProtocol    `json:"protocols,omitempty"`
	Conformances []SwiftConformance `json:"conformances,omitempty"`
	Warnings     []string           `json:"warnings,omitempty"`
}

// SwiftType is one nominal type context descriptor (class, struct or enum).
type SwiftType struct {
	Kind          string       `json:"kind"`
	Name          string       `json:"name"`
	QualifiedName string       `json:"qualified_name,omitempty"`
	Module        string       `json:"module,omitempty"`
	Address       uint64       `json:"address,omitempty"`
	Superclass    string       `json:"superclass,omitempty"`
	Fields        []SwiftField `json:"fields,omitempty"`
	Protocols     []string     `json:"protocols,omitempty"`
}

// SwiftField is one field record from a type's field descriptor.
type SwiftField struct {
	Name  string `json:"name"`
	Type  string `json:"type,omitempty"`
	Flags uint32 `json:"flags,omitempty"`
}

// SwiftProtocol is one Swift protocol descriptor.
type SwiftProtocol struct {
	Name                       string   `json:"name"`
	QualifiedName              string   `json:"qualified_name,omitempty"`
	Module                     string   `json:"module,omitempty"`
	Address                    uint64   `json:"address,omitempty"`
	AssociatedTypes            []string `json:"associated_types,omitempty"`
	NumRequirements            uint32   `json:"num_requirements,omitempty"`
	NumRequirementsInSignature uint32   `json:"num_requirements_in_signature,omitempty"`
}

// SwiftConformance is one protocol conformance record from __swift5_proto.
type SwiftConformance struct {
	Type     string `json:"type"`
	Protocol string `json:"protocol"`
	Address  uint64 `json:"address,omitempty"`
}
