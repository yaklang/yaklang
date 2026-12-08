// Package gvisor is the vendored netstack/gvisor TCP/IP stack used by
// common/lowtun.
//
// The stack is a third-party implementation detail of the network tunnel; the
// script-facing wrapper is common/lowtun itself. The decision covers the whole
// vendored subtree and lives in a stable doc file so re-vendoring does not drop
// it.
//
//yak:reflect-deny-pkg subtree
package gvisor
