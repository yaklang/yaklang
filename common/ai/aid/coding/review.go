package coding

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	ReviewRangeAuto    = "auto"
	ReviewRangeBranch  = "branch"
	ReviewRangeSession = "session"
	ReviewRangeWorking = "working"
	ReviewRangeCommit  = "commit"
	ReviewFileLimit    = 2 * 1024 * 1024
	ReviewTotalLimit   = 24 * 1024 * 1024
	ReviewCountLimit   = 5000
)

type ReviewSource struct {
	Text   string `json:"text,omitempty"`
	Digest string `json:"digest"`
	Notice string `json:"notice,omitempty"`
}
type ReviewBaseline struct {
	BaseRef      string                  `json:"-"` // Resolved from the worktree record, including existing sessions.
	Root         string                  `json:"root"`
	GitRoot      string                  `json:"git_root,omitempty"`
	Relative     string                  `json:"relative,omitempty"`
	Tree         string                  `json:"tree,omitempty"`
	Ref          string                  `json:"ref,omitempty"`
	InitialHead  string                  `json:"initial_head,omitempty"`
	InitialDirty bool                    `json:"initial_dirty,omitempty"`
	Late         bool                    `json:"late,omitempty"`
	Error        string                  `json:"error,omitempty"`
	Files        map[string]ReviewSource `json:"files,omitempty"`
}
type ReviewFile struct {
	Hunks   []ReviewHunk `json:"hunks,omitempty"`
	Version string       `json:"version"`
	Path    string       `json:"path"`
	OldPath string       `json:"old_path,omitempty"`
	Status  string       `json:"status"`
	Before  string       `json:"before"`
	After   string       `json:"after"`
	Notice  string       `json:"notice,omitempty"`
}
type ReviewHunk struct {
	BeforeOffset, BeforeCount, AfterOffset, AfterCount int
}
type ReviewCommit struct{ ID, Title string }
type ReviewComparison struct {
	Base, BaseRef, Head, Version, Range string
	Files                               []ReviewFile
	Commits                             []ReviewCommit
}

func reviewHash(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }

// A private index captures the source checkout without changing the user's index,
// branch, files or HEAD. An app-owned ref keeps its tree alive through Git GC.
func CaptureReviewBaseline(ctx context.Context, root, owner, fixedCommit string) ReviewBaseline {
	baseline := ReviewBaseline{Root: root}
	canonical, isGit, err := Source(ctx, root)
	if err != nil {
		baseline.Error = fmt.Sprintf("source directory unavailable: %v", err)
		return baseline
	}
	root, baseline.Root = canonical, canonical
	if !isGit {
		baseline.Files, err = reviewDirectory(ctx, root)
		if err != nil {
			baseline.Error = err.Error()
		}
		return baseline
	}
	repo, err := InspectRepository(ctx, root)
	if err != nil {
		baseline.Error = err.Error()
		return baseline
	}
	baseline.GitRoot, baseline.Relative = repo.Root, repo.RelativeDirectory
	head, _ := git(ctx, root, "rev-parse", "--verify", "HEAD")
	baseline.InitialHead = strings.TrimSpace(string(head))
	if fixedCommit != "" {
		tree, e := git(ctx, root, "rev-parse", "--verify", "--end-of-options", fixedCommit+"^{commit}")
		if e != nil {
			baseline.Error = e.Error()
		} else {
			baseline.Tree = strings.TrimSpace(string(tree))
		}
		return baseline
	}
	status, e := git(ctx, root, "--literal-pathspecs", "status", "--porcelain", "--", ".")
	if e != nil {
		baseline.Error = e.Error()
		return baseline
	}
	baseline.InitialDirty = len(status) != 0
	dir, e := os.MkdirTemp("", "yak-review-index-")
	if e != nil {
		baseline.Error = e.Error()
		return baseline
	}
	defer os.RemoveAll(dir) // Only our temporary index allocation, never source files.
	run := func(args ...string) ([]byte, error) {
		timeout, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(timeout, "git", append([]string{"-C", repo.Root, "--literal-pathspecs"}, args...)...)
		for _, env := range os.Environ() {
			if !strings.HasPrefix(env, "GIT_") {
				cmd.Env = append(cmd.Env, env)
			}
		}
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+filepath.Join(dir, "index"), "GIT_TERMINAL_PROMPT=0")
		out, err := cmd.CombinedOutput()
		if err != nil {
			return nil, fmt.Errorf("capture review baseline: %w: %s", err, out)
		}
		return out, nil
	}
	if baseline.InitialHead == "" {
		_, err = run("read-tree", "--empty")
	} else {
		_, err = run("read-tree", baseline.InitialHead)
	}
	if err == nil {
		_, err = run("add", "-A", "--", repo.RelativeDirectory)
	}
	var tree []byte
	if err == nil {
		tree, err = run("write-tree")
	}
	if err == nil {
		baseline.Tree = strings.TrimSpace(string(tree))
		baseline.Ref = "refs/yakit-review/" + reviewHash([]byte(owner+"\x00"+root))
		_, err = git(ctx, repo.Root, "update-ref", baseline.Ref, baseline.Tree)
	}
	if err != nil {
		baseline.Error = err.Error()
	}
	return baseline
}

func ReleaseReviewBaseline(ctx context.Context, baseline ReviewBaseline) error {
	if baseline.Ref == "" {
		return nil
	}
	if !strings.HasPrefix(baseline.Ref, "refs/yakit-review/") || len(baseline.Tree) < 40 {
		return fmt.Errorf("invalid review baseline ref")
	}
	_, err := git(ctx, baseline.GitRoot, "rev-parse", "--verify", "--quiet", baseline.Ref)
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return nil
		}
		return err
	}
	_, err = git(ctx, baseline.GitRoot, "update-ref", "-d", baseline.Ref, baseline.Tree)
	return err
}

func reviewLocalSource(root, path string) (ReviewSource, error) {
	full := filepath.Join(root, filepath.FromSlash(path))
	if filepath.IsAbs(path) || !Contains(root, full) {
		return ReviewSource{}, fmt.Errorf("review path outside project")
	}
	info, err := os.Lstat(full)
	if err != nil {
		return ReviewSource{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(full)
		return ReviewSource{Digest: reviewHash([]byte(target)), Notice: "symbolic-link"}, err
	}
	if !info.Mode().IsRegular() {
		return ReviewSource{Notice: "not-regular-file", Digest: info.Mode().String()}, nil
	}
	real, err := filepath.EvalSymlinks(full)
	if err != nil || !Contains(root, real) {
		return ReviewSource{}, fmt.Errorf("review path resolves outside project")
	}
	if info.Size() > ReviewFileLimit {
		return ReviewSource{Notice: "file-too-large", Digest: fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano())}, nil
	}
	f, err := os.Open(full)
	if err != nil {
		return ReviewSource{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, ReviewFileLimit+1))
	if err != nil {
		return ReviewSource{}, err
	}
	return reviewText(data), nil
}
func reviewText(data []byte) ReviewSource {
	source := ReviewSource{Digest: reviewHash(data)}
	if len(data) > ReviewFileLimit {
		source.Notice = "file-too-large"
	} else if !utf8.Valid(data) || strings.IndexByte(string(data), 0) >= 0 {
		source.Notice = "binary-file"
	} else {
		source.Text = string(data)
	}
	return source
}
func reviewDirectory(ctx context.Context, root string) (map[string]ReviewSource, error) {
	files := make(map[string]ReviewSource)
	total := 0
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == root {
			return nil
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if len(files) >= ReviewCountLimit {
			return fmt.Errorf("project exceeds %d review files", ReviewCountLimit)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		source, err := reviewLocalSource(root, rel)
		if err != nil {
			return err
		}
		total += len(source.Text)
		if total > ReviewTotalLimit {
			source.Text, source.Notice = "", "comparison-too-large"
		}
		files[filepath.ToSlash(rel)] = source
		return nil
	})
	return files, err
}
func reviewGitSource(ctx context.Context, repo, tree, path string) (ReviewSource, error) {
	if tree == "" {
		return ReviewSource{}, nil
	}
	object := tree + ":" + filepath.ToSlash(path)
	size, err := git(ctx, repo, "cat-file", "-s", object)
	if err != nil {
		return ReviewSource{}, err
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(size)), 10, 64)
	if err != nil {
		return ReviewSource{}, err
	}
	hash, err := git(ctx, repo, "rev-parse", "--verify", "--end-of-options", object)
	if err != nil {
		return ReviewSource{}, err
	}
	if n > ReviewFileLimit {
		return ReviewSource{Notice: "file-too-large", Digest: strings.TrimSpace(string(hash))}, nil
	}
	data, err := git(ctx, repo, "cat-file", "blob", object)
	if err != nil {
		return ReviewSource{}, err
	}
	return reviewText(data), nil
}

type reviewChange struct{ status, path, old string }

func reviewChanges(data []byte) ([]reviewChange, error) {
	parts := strings.Split(string(data), "\x00")
	var result []reviewChange
	for i := 0; i < len(parts)-1; {
		status := parts[i]
		i++
		if status == "" || i >= len(parts)-1 {
			return nil, fmt.Errorf("invalid git diff names")
		}
		path := parts[i]
		i++
		item := reviewChange{status: status[:1], path: path}
		if status[0] == 'R' || status[0] == 'C' {
			if i >= len(parts)-1 {
				return nil, fmt.Errorf("invalid git rename")
			}
			item.old, item.path, item.status = path, parts[i], "R"
			i++
		}
		result = append(result, item)
	}
	return result, nil
}

// A worktree has an explicit base. A regular checkout only has a private
// snapshot tree, which cannot be used as a commit in a three-dot comparison.
func reviewBranchBase(ctx context.Context, baseline ReviewBaseline, head string) (string, string, error) {
	base := baseline.InitialHead
	var candidates []string
	if baseline.Ref == "" {
		base = baseline.Tree
		if baseline.BaseRef != "" && baseline.BaseRef != "HEAD" {
			candidates = []string{baseline.BaseRef}
		}
	} else {
		candidates = []string{"refs/remotes/origin/HEAD", "refs/remotes/origin/main", "refs/remotes/origin/master", "refs/heads/main", "refs/heads/master"}
	}
	label := base
	for _, ref := range candidates {
		resolved, err := git(ctx, baseline.GitRoot, "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
		if err == nil {
			base, label = strings.TrimSpace(string(resolved)), ref
			break
		}
	}
	if base == "" || head == "" {
		return "", "", fmt.Errorf("branch comparison requires a base commit and HEAD")
	}
	common, err := git(ctx, baseline.GitRoot, "merge-base", base, head)
	if err != nil {
		return "", "", fmt.Errorf("cannot find a common ancestor for %s and HEAD: %w", label, err)
	}
	return strings.TrimSpace(string(common)), label, nil
}

var reviewHunkHeader = regexp.MustCompile(`(?m)^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// Keep Git's choice of changed lines even when the same text occurs multiple
// times. Send only offsets: the UI already has both blobs for its inline diff.
func reviewGitHunks(ctx context.Context, repo, before, after string) ([]ReviewHunk, error) {
	patch, err := git(ctx, repo, "diff", "--no-color", "--no-ext-diff", "--no-textconv", "--diff-algorithm=myers", "-U0", before, after, "--")
	if err != nil {
		return nil, err
	}
	lineRange := func(start, length []byte) (int, int) {
		offset, _ := strconv.Atoi(string(start))
		count := 1
		if len(length) != 0 {
			count, _ = strconv.Atoi(string(length))
		}
		// An empty side points just after the preceding line.
		if count > 0 {
			offset--
		}
		return offset, count
	}
	var hunks []ReviewHunk
	for _, match := range reviewHunkHeader.FindAllSubmatch(patch, -1) {
		var h ReviewHunk
		h.BeforeOffset, h.BeforeCount = lineRange(match[1], match[2])
		h.AfterOffset, h.AfterCount = lineRange(match[3], match[4])
		hunks = append(hunks, h)
	}
	return hunks, nil
}

func CompareReview(ctx context.Context, baseline ReviewBaseline, scope, commit string) (*ReviewComparison, error) {
	if baseline.Error != "" {
		return nil, fmt.Errorf("review baseline unavailable: %s", baseline.Error)
	}
	root, err := Directory(baseline.Root)
	if err != nil || root != baseline.Root {
		return nil, fmt.Errorf("review directory identity changed")
	}
	if scope == "" || (scope == ReviewRangeAuto && baseline.GitRoot == "") {
		scope = ReviewRangeSession
	}
	result := &ReviewComparison{Range: scope, Base: baseline.Tree}
	var changes []reviewChange
	var current map[string]ReviewSource
	target := ""
	if baseline.GitRoot == "" {
		if scope != ReviewRangeSession {
			return nil, fmt.Errorf("comparison range requires a Git repository")
		}
		current, err = reviewDirectory(ctx, root)
		if err != nil {
			return nil, err
		}
		seen := make(map[string]bool)
		for path, source := range current {
			seen[path] = true
			old, exists := baseline.Files[path]
			if !exists {
				changes = append(changes, reviewChange{status: "A", path: path})
			} else if old.Digest != source.Digest {
				changes = append(changes, reviewChange{status: "M", path: path})
			}
		}
		for path := range baseline.Files {
			if !seen[path] {
				changes = append(changes, reviewChange{status: "D", path: path})
			}
		}
	} else {
		repo, err := InspectRepository(ctx, root)
		if err != nil || repo.Root != baseline.GitRoot || repo.RelativeDirectory != baseline.Relative {
			return nil, fmt.Errorf("review repository identity changed")
		}
		head, headErr := git(ctx, root, "rev-parse", "--verify", "HEAD")
		if headErr != nil && baseline.InitialHead != "" {
			return nil, headErr
		}
		result.Head = strings.TrimSpace(string(head))
		if scope == ReviewRangeBranch || scope == ReviewRangeAuto {
			base, ref, err := reviewBranchBase(ctx, baseline, result.Head)
			if err != nil && scope == ReviewRangeBranch {
				return nil, err
			}
			// With no branch commits, keep the ordinary editing workflow.
			// A branch review always reads the two immutable commits, never the index.
			switch {
			case err == nil && (scope == ReviewRangeBranch || base != result.Head):
				scope, result.Base, result.BaseRef, target = ReviewRangeBranch, base, ref, result.Head
			case result.Head != baseline.InitialHead:
				scope = ReviewRangeWorking
			default:
				scope = ReviewRangeSession
			}
			result.Range = scope
		}
		switch scope {
		case ReviewRangeSession, ReviewRangeBranch:
		case ReviewRangeWorking:
			result.Base = result.Head
		case ReviewRangeCommit:
			if commit == "" {
				return nil, fmt.Errorf("commit required")
			}
			resolved, err := git(ctx, root, "rev-parse", "--verify", "--end-of-options", commit+"^{commit}")
			if err != nil {
				return nil, err
			}
			target = strings.TrimSpace(string(resolved))
			result.Head = target
			parent, err := git(ctx, root, "rev-parse", "--verify", target+"^1")
			if err == nil {
				result.Base = strings.TrimSpace(string(parent))
			} else {
				result.Base = ""
			}
		default:
			return nil, fmt.Errorf("unknown comparison range")
		}
		if result.Base == "" {
			empty, err := git(ctx, root, "mktree")
			if err != nil {
				return nil, err
			}
			result.Base = strings.TrimSpace(string(empty))
		}
		args := []string{"--literal-pathspecs", "diff", "--no-ext-diff", "--no-textconv", "--name-status", "-z", "-M", result.Base}
		if target != "" {
			args = append(args, target)
		}
		args = append(args, "--", baseline.Relative)
		names, err := git(ctx, baseline.GitRoot, args...)
		if err != nil {
			return nil, err
		}
		changes, err = reviewChanges(names)
		if err != nil {
			return nil, err
		}
		if target == "" {
			untracked, err := git(ctx, baseline.GitRoot, "--literal-pathspecs", "ls-files", "--others", "--exclude-standard", "-z", "--", baseline.Relative)
			if err != nil {
				return nil, err
			}
			for _, path := range strings.Split(string(untracked), "\x00") {
				if path != "" {
					changes = append(changes, reviewChange{status: "?", path: path})
				}
			}
		}
		logArgs := []string{"log", "-20", "--format=%H%x09%s"}
		if scope == ReviewRangeBranch {
			logArgs = append(logArgs, result.Base+".."+result.Head)
		}
		log, err := git(ctx, root, logArgs...)
		if err == nil {
			for _, line := range strings.Split(strings.TrimSpace(string(log)), "\n") {
				fields := strings.SplitN(line, "\t", 2)
				if len(fields) == 2 {
					result.Commits = append(result.Commits, ReviewCommit{fields[0], fields[1]})
				}
			}
		}
	}

	// Git considers a baseline-only untracked file deleted because it is absent
	// from the user's index. Reconcile it with ls-files before reading either side.
	byPath := make(map[string]int)
	merged := make([]reviewChange, 0, len(changes))
	for _, change := range changes {
		if i, ok := byPath[change.path]; ok && change.status == "?" && merged[i].status == "D" {
			merged[i].status = "U"
		} else {
			byPath[change.path] = len(merged)
			merged = append(merged, change)
		}
	}
	changes = merged
	if len(changes) > ReviewCountLimit {
		return nil, fmt.Errorf("comparison exceeds %d changed files", ReviewCountLimit)
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].path < changes[j].path })
	budget := 0
	var digests []string
	for _, change := range changes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		path, oldPath := change.path, change.old
		if oldPath == "" {
			oldPath = path
		}
		gitOldPath := oldPath
		before, after := ReviewSource{}, ReviewSource{}
		var err error
		if baseline.GitRoot == "" {
			before, after = baseline.Files[oldPath], current[path]
		} else {
			if change.status != "A" && change.status != "?" {
				before, err = reviewGitSource(ctx, baseline.GitRoot, result.Base, oldPath)
				if err != nil {
					return nil, err
				}
			}
			relative, relErr := filepath.Rel(baseline.Root, filepath.Join(baseline.GitRoot, path))
			if relErr != nil || !Contains(baseline.Root, filepath.Join(baseline.GitRoot, path)) {
				return nil, fmt.Errorf("diff path outside project")
			}
			path = filepath.ToSlash(relative)
			if change.status != "D" {
				if target != "" {
					after, err = reviewGitSource(ctx, baseline.GitRoot, target, change.path)
				} else {
					after, err = reviewLocalSource(baseline.Root, path)
				}
				if err != nil {
					return nil, err
				}
			}
			relativeOld, err := filepath.Rel(baseline.Root, filepath.Join(baseline.GitRoot, oldPath))
			if err != nil || !Contains(baseline.Root, filepath.Join(baseline.GitRoot, oldPath)) {
				return nil, fmt.Errorf("old diff path outside project")
			}
			oldPath = filepath.ToSlash(relativeOld)
		}
		if change.status == "U" && before.Digest == after.Digest {
			continue
		}
		status := change.status
		if status == "U" {
			status = "M"
		}
		item := ReviewFile{Path: path, Status: status, Before: before.Text, After: after.Text}
		if change.old != "" {
			item.OldPath = oldPath
		}
		if before.Notice != "" {
			item.Notice = before.Notice
		}
		if after.Notice != "" {
			item.Notice = after.Notice
		}
		budget += len(item.Before) + len(item.After)
		if budget > ReviewTotalLimit {
			item.Before, item.After, item.Notice = "", "", "comparison-too-large"
		}
		if target != "" && item.Notice == "" && item.Before != "" && item.After != "" && item.Before != item.After {
			item.Hunks, err = reviewGitHunks(ctx, baseline.GitRoot, result.Base+":"+gitOldPath, target+":"+change.path)
			if err != nil {
				return nil, err
			}
		}
		item.Version = reviewHash([]byte(path + "\x00" + oldPath + "\x00" + status + "\x00" + before.Digest + "\x00" + after.Digest))
		result.Files = append(result.Files, item)
		digests = append(digests, change.path+"\x00"+change.status+"\x00"+before.Digest+"\x00"+after.Digest)
	}
	data, _ := json.Marshal([]interface{}{root, scope, result.Base, result.Head, digests})
	result.Version = reviewHash(data)
	return result, nil
}
