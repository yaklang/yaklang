// Package automotive provides opt-in review rules for selected AUTOSAR C++14
// AP 19-03 and MISRA C:2012 practices. These partial checks are kept separate
// from the default vulnerability scan.
package automotive

import "embed"

// Rules contains one SyntaxFlow file per check, keyed by its clause number.
// The MC- prefix distinguishes MISRA C checks from AUTOSAR checks.
//
//go:embed *.sf
var Rules embed.FS
