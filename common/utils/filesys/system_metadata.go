package filesys

import (
	"io/fs"
	"strings"
)

// macOS Finder hides a handful of bookkeeping entries that its own helpers
// (Finder, Spotlight, fseventsd, volume maintenance) write next to the user's
// real files. They are not user content, they are never interesting in a
// directory tree, and macOS users expect `ls` / Finder not to show them.
//
// This file is the single source of truth for that rule. Both consumers read it:
//
//   - directory listing: yakurl `file://` op=list (common/yak/yakurl/fs.go)
//   - file monitoring:   the poll snapshot built by filesys.GetCurrentFileTree,
//     which backs filesys.WatchPath and therefore the local file monitor
//
// Deliberately NOT listed here: ordinary user-visible dotfiles such as .git,
// .env, .gitignore, .github, .vscode. Those stay visible; hiding them would be
// a different (and user-hostile) product decision.
var macOSSystemMetadataNames = map[string]struct{}{
	".DS_Store":               {},
	".Spotlight-V100":         {},
	".Trashes":                {},
	".fseventsd":              {},
	".TemporaryItems":         {},
	".DocumentRevisions-V100": {},
	".apdisk":                 {},
	".VolumeIcon.icns":        {},
}

// macOSSystemMetadataPrefixes covers AppleDouble resource-fork companions:
// `._foo.txt` is metadata attached to `foo.txt`, not a file the user created.
var macOSSystemMetadataPrefixes = []string{"._"}

// IsSystemMetadataName reports whether name is a macOS system metadata entry.
func IsSystemMetadataName(name string) bool {
	if name == "" {
		return false
	}
	if _, ok := macOSSystemMetadataNames[name]; ok {
		return true
	}
	for _, prefix := range macOSSystemMetadataPrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// FilterSystemMetadataEntries returns entries with macOS system metadata
// removed. The input slice is never mutated; the original is returned untouched
// when there is nothing to filter.
func FilterSystemMetadataEntries(entries []fs.DirEntry) []fs.DirEntry {
	if len(entries) == 0 {
		return entries
	}
	filtered := make([]fs.DirEntry, 0, len(entries))
	for _, entry := range entries {
		if entry != nil && IsSystemMetadataName(entry.Name()) {
			continue
		}
		filtered = append(filtered, entry)
	}
	return filtered
}
