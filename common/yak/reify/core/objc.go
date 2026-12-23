package core

// ObjectiveCReport is the compiler-owned Objective-C runtime metadata
// recovered from Mach-O sections. It is stored on LanguageReport so a caller
// reads it through the language layer instead of parsing container sections.
// Every slice is ordered by name or address to keep JSON and text output
// deterministic.
type ObjectiveCReport struct {
	ImageInfo    *ObjectiveCImageInfo    `json:"image_info,omitempty"`
	Classes      []ObjectiveCClass       `json:"classes,omitempty"`
	Categories   []ObjectiveCCategory    `json:"categories,omitempty"`
	Protocols    []ObjectiveCProtocol    `json:"protocols,omitempty"`
	Selectors    []ObjectiveCSelector    `json:"selectors,omitempty"`
	MsgSendStubs []ObjectiveCMsgSendStub `json:"msg_send_stubs,omitempty"`
	ClassRefs    []string                `json:"class_refs,omitempty"`
	Warnings     []string                `json:"warnings,omitempty"`
}

// ObjectiveCImageInfo is the payload of the __objc_imageinfo section.
type ObjectiveCImageInfo struct {
	Version uint32 `json:"version"`
	Flags   uint32 `json:"flags"`
}

// ObjectiveCMethod is one method list entry. Address is the IMP; protocol
// method lists normally leave it zero. Selector is the method name.
type ObjectiveCMethod struct {
	Name    string `json:"name"`
	Types   string `json:"types,omitempty"`
	Address uint64 `json:"address,omitempty"`
}

// ObjectiveCProperty is one property list entry.
type ObjectiveCProperty struct {
	Name       string `json:"name"`
	Attributes string `json:"attributes,omitempty"`
}

// ObjectiveCIvar is one instance variable record. Offset is the byte offset
// read through ivar_t.offset, and Alignment is the raw alignment field.
type ObjectiveCIvar struct {
	Name      string `json:"name"`
	Type      string `json:"type,omitempty"`
	Offset    uint32 `json:"offset,omitempty"`
	Size      uint32 `json:"size,omitempty"`
	Alignment uint32 `json:"alignment,omitempty"`
}

// ObjectiveCMetaclass is the class object paired with an ObjectiveCClass.
// Class methods live on the class's ClassMethods field; this value records the
// metaclass address, flags, size and superclass.
type ObjectiveCMetaclass struct {
	Name          string `json:"name,omitempty"`
	Address       uint64 `json:"address,omitempty"`
	Superclass    string `json:"superclass,omitempty"`
	Flags         uint32 `json:"flags,omitempty"`
	InstanceStart uint32 `json:"instance_start,omitempty"`
	InstanceSize  uint32 `json:"instance_size,omitempty"`
}

// ObjectiveCClass is one class_t and its class_ro_t data.
type ObjectiveCClass struct {
	Name              string               `json:"name"`
	Address           uint64               `json:"address,omitempty"`
	Superclass        string               `json:"superclass,omitempty"`
	SuperclassAddress uint64               `json:"superclass_address,omitempty"`
	Flags             uint32               `json:"flags,omitempty"`
	InstanceStart     uint32               `json:"instance_start,omitempty"`
	InstanceSize      uint32               `json:"instance_size,omitempty"`
	Methods           []ObjectiveCMethod   `json:"methods,omitempty"`
	ClassMethods      []ObjectiveCMethod   `json:"class_methods,omitempty"`
	Properties        []ObjectiveCProperty `json:"properties,omitempty"`
	ClassProperties   []ObjectiveCProperty `json:"class_properties,omitempty"`
	Ivars             []ObjectiveCIvar     `json:"ivars,omitempty"`
	Protocols         []string             `json:"protocols,omitempty"`
	Metaclass         *ObjectiveCMetaclass `json:"metaclass,omitempty"`
}

// ObjectiveCCategory is one category_t record. Class is the extended class
// name and Name is the category name.
type ObjectiveCCategory struct {
	Name            string               `json:"name"`
	Class           string               `json:"class"`
	Address         uint64               `json:"address,omitempty"`
	ClassAddress    uint64               `json:"class_address,omitempty"`
	Methods         []ObjectiveCMethod   `json:"methods,omitempty"`
	ClassMethods    []ObjectiveCMethod   `json:"class_methods,omitempty"`
	Properties      []ObjectiveCProperty `json:"properties,omitempty"`
	ClassProperties []ObjectiveCProperty `json:"class_properties,omitempty"`
	Protocols       []string             `json:"protocols,omitempty"`
}

// ObjectiveCProtocol is one protocol_t record.
type ObjectiveCProtocol struct {
	Name                    string               `json:"name"`
	Address                 uint64               `json:"address,omitempty"`
	Protocols               []string             `json:"protocols,omitempty"`
	InstanceMethods         []ObjectiveCMethod   `json:"instance_methods,omitempty"`
	ClassMethods            []ObjectiveCMethod   `json:"class_methods,omitempty"`
	OptionalInstanceMethods []ObjectiveCMethod   `json:"optional_instance_methods,omitempty"`
	OptionalClassMethods    []ObjectiveCMethod   `json:"optional_class_methods,omitempty"`
	Properties              []ObjectiveCProperty `json:"properties,omitempty"`
	ClassProperties         []ObjectiveCProperty `json:"class_properties,omitempty"`
}

// ObjectiveCSelector is one selector string referenced by the image. Address
// is the selector string; RefAddress is the __objc_selrefs slot when known.
type ObjectiveCSelector struct {
	Name       string `json:"name"`
	Address    uint64 `json:"address,omitempty"`
	RefAddress uint64 `json:"ref_address,omitempty"`
}

// ObjectiveCMsgSendStub maps an __objc_stubs entry to its selector.
type ObjectiveCMsgSendStub struct {
	Address  uint64 `json:"address"`
	Selector string `json:"selector"`
}
