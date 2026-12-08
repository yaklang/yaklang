// Package ypb holds the protobuf/gRPC transport types of the Yak gRPC server.
//
// Generated transport structs are plumbing between processes; scripts interact
// with the higher-level yakgrpc helpers, not with these messages. The decision
// covers the whole generated subtree and lives in a stable doc file so
// regenerating the .pb.go files does not drop it.
//
//yak:reflect-deny-pkg subtree
package ypb
