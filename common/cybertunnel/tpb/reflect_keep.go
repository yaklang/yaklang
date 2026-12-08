package tpb

// Go's protobuf runtime exposes the reflection view of the generated messages
// through (*T).ProtoReflect() (protoreflect.Message.Get / GetUnknown), so these
// protobuf reflection value types are part of the script-visible surface. The
// third-party module cannot carry an in-repo directive.
//yak:reflect-keep type:google.golang.org/protobuf/reflect/protoreflect.Value
//yak:reflect-keep type:google.golang.org/protobuf/reflect/protoreflect.RawFields
