// Package tpb holds the cybertunnel protobuf transport messages.
//
// The generated messages are handed to scripts by the tunnel helpers, and Go's
// protobuf runtime exposes their reflection view through
// (*T).ProtoReflect() protoreflect.Message. The protobuf reflection value types
// are therefore part of the script-visible surface; they are declared here
// (next to the generated messages, in a stable doc file the generator never
// rewrites) because the third-party module itself cannot carry an in-repo
// directive.
//
//yak:reflect-keep type:google.golang.org/protobuf/reflect/protoreflect.Value # protoreflect.Message.Get
//yak:reflect-keep type:google.golang.org/protobuf/reflect/protoreflect.RawFields # protoreflect.Message.GetUnknown
package tpb
