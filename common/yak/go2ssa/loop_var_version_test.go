package go2ssa

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGoBuildConstraintVersion(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		want string
	}{
		{"no_constraint", "package p\n", ""},
		{"directive", "//go:build go1.22\n\npackage p\n", "go1.22"},
		{"or_same_version", "//go:build go1.22 || go1.23\npackage p\n", "go1.22"},
		{"or_without_version", "//go:build linux || (windows && go1.22)\npackage p\n", ""},
		{"and_version", "//go:build linux && go1.22\npackage p\n", "go1.22"},
		{"negated_version", "//go:build !go1.22\npackage p\n", ""},
		{"bare_go1", "//go:build go1\npackage p\n", "go1"},
		{"bom", "\ufeff//go:build go1.22\npackage p\n", "go1.22"},
		{"crlf", "//go:build go1.22\r\npackage p\r\n", "go1.22"},
		{"after_block_comment", "/* license */\n//go:build go1.22\npackage p\n", "go1.22"},
		{"same_line_block_comment", "/* c */ //go:build go1.22\npackage p\n", "go1.22"},
		{"inside_block_comment", "/*\n//go:build go1.22\n*/\npackage p\n", ""},
		{"after_package", "package p\n//go:build go1.22\n", ""},
		{"legacy_plus_build", "// +build go1.22\n\npackage p\n", ""},
		{"other_header_comments", "// Copyright 2026\n//go:build go1.22\npackage p\n", "go1.22"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, goBuildConstraintVersion(tc.src))
		})
	}
}
