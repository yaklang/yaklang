package filesys

import (
	"context"
	"os"
	"strconv"
	"strings"

	"github.com/yaklang/yaklang/common/log"
	fi "github.com/yaklang/yaklang/common/utils/filesys/filesys_interface"
)

// archiveLooseKey groups paths that do not live inside an archive. They share
// one batch: a loose .class does not open a JAR, so there is nothing to release
// between them.
const archiveLooseKey = "\x00loose"

// ArchiveGroupKey returns the innermost archive prefix that owns path
// (…/x.jar, …/x.war, …/x.ear, …/x.par, …/x.zip). A path outside every archive
// returns the empty string. The comparison is case-insensitive and accepts
// both slash styles, matching the walk's normalized entries.
func ArchiveGroupKey(path string) string {
	normalized := strings.ToLower(strings.ReplaceAll(path, "\\", "/"))
	best := -1
	extLen := 0
	for _, ext := range []string{".jar/", ".war/", ".ear/", ".par/", ".zip/"} {
		if i := strings.LastIndex(normalized, ext); i > best {
			best = i
			extLen = len(ext) - 1
		}
	}
	if best < 0 {
		return ""
	}
	return normalized[:best+extLen]
}

// ArchiveWindow returns how many archive groups one prepare batch may open at
// once. YAK_SSA_ARCHIVE_WINDOW overrides the default of 16; an invalid or
// non-positive value keeps the default so a typo cannot disable the bound.
func ArchiveWindow() int {
	const def = 16
	raw := strings.TrimSpace(os.Getenv("YAK_SSA_ARCHIVE_WINDOW"))
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return def
	}
	return n
}

// PrefetchByArchive loads paths in bounded archive batches. Paths are grouped
// by keyOf (ArchiveGroupKey for Java sources), at most window groups are read
// at a time, and ReleasePreparationCaches runs after every batch. A project
// with hundreds of JARs therefore keeps only one window of archive readers and
// their class graphs alive instead of all of them until the stage ends.
//
// The caller's cache keeps the produced source bytes; releasing the producer
// caches only drops parser/reader scratch state. keyOf returning "" or the path
// itself marks a loose file; all loose files share one batch.
func (s *FileCache) PrefetchByArchive(
	ctx context.Context,
	base fi.FileSystem,
	paths []string,
	workers int,
	window int,
	keyOf func(string) string,
	onProgress func(done, total int),
) error {
	if s == nil || base == nil || len(paths) == 0 {
		return nil
	}
	if window < 1 {
		window = 1
	}
	if keyOf == nil {
		keyOf = ArchiveGroupKey
	}

	groups := make(map[string][]string)
	order := make([]string, 0, 32)
	for _, path := range paths {
		key := keyOf(path)
		if key == "" || key == path {
			key = archiveLooseKey
		}
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], path)
	}
	if len(order) <= 1 {
		return s.Prefetch(ctx, base, paths, workers, onProgress)
	}

	var doneBefore int
	for start := 0; start < len(order); start += window {
		end := start + window
		if end > len(order) {
			end = len(order)
		}
		batch := make([]string, 0, 1024)
		for _, key := range order[start:end] {
			batch = append(batch, groups[key]...)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		log.Infof("[ssa-compile] archive window %d-%d/%d: groups=%d files=%d",
			start+1, end, len(order), end-start, len(batch))
		if err := s.Prefetch(ctx, base, batch, workers, func(done, total int) {
			if onProgress != nil {
				onProgress(doneBefore+done, len(paths))
			}
		}); err != nil {
			ReleasePreparationCaches(base)
			return err
		}
		doneBefore += len(batch)
		ReleasePreparationCaches(base)
	}
	return nil
}
