package filesys

import (
	"io/fs"
	"os"
	"strings"
	"sync/atomic"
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

// ShowSystemMetadataEnv restores the old behaviour when set to 1/true/yes/on:
// system metadata entries are listed and monitored again. It exists for users
// who genuinely want to inspect .DS_Store & friends.
const ShowSystemMetadataEnv = "YAK_FILESYS_SHOW_SYSTEM_METADATA"

var showSystemMetadata atomic.Bool

func init() {
	showSystemMetadata.Store(parseShowSystemMetadataEnv(os.Getenv(ShowSystemMetadataEnv)))
}

func parseShowSystemMetadataEnv(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// ShowSystemMetadata reports whether the default hiding is disabled.
func ShowSystemMetadata() bool { return showSystemMetadata.Load() }

// SetShowSystemMetadata overrides the default hiding at runtime. Primarily for
// tests and for callers that own their own UI switch.
func SetShowSystemMetadata(show bool) { showSystemMetadata.Store(show) }

// IsSystemMetadataName reports whether name is a macOS system metadata entry.
// It is a pure pattern match and ignores ShowSystemMetadata.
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

// ShouldHideSystemMetadata reports whether name must be dropped from a listing
// or a monitor snapshot right now. It combines the rule with the runtime switch,
// so callers only need this single call.
func ShouldHideSystemMetadata(name string) bool {
	if ShowSystemMetadata() {
		return false
	}
	return IsSystemMetadataName(name)
}

// FilterSystemMetadataEntries returns entries with macOS system metadata
// removed. The input slice is never mutated; the original is returned untouched
// when nothing has to be dropped or when ShowSystemMetadata is on.
func FilterSystemMetadataEntries(entries []fs.DirEntry) []fs.DirEntry {
	if len(entries) == 0 || ShowSystemMetadata() {
		return entries
	}
	filtered := make([]fs.DirEntry, 0, len(entries))
	for _, entry := range entries {
		if entry != nil && ShouldHideSystemMetadata(entry.Name()) {
			continue
		}
		filtered = append(filtered, entry)
	}
	return filtered
}
