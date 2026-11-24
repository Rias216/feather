package repo

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type Request struct {
	Action           string
	Path             string
	Staged           bool
	Combined         bool
	Text             string
	Remote           string
	Create           bool
	ExpectedBranch   string
	ExpectedUpstream string
	ExpectedHead     string
	Query            string
	State            string
	Page             int
	Number           int
}

type Branch struct {
	Name     string `json:"name"`
	Current  bool   `json:"current"`
	Remote   bool   `json:"remote"`
	Upstream string `json:"upstream"`
}

type Result struct {
	Diff       string
	PatchID    string
	Truncated  bool
	Branches   []Branch
	Commits    []Commit
	Stashes    []Stash
	Remotes    []string
	AvatarURL  string
	AvatarURLs map[string]string
	Output     string
	Status     *Status
	Hosting    *HostingResult
}

// Same root.
func SameRoot(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// Execute request.
func Execute(parent context.Context, root string, request Request) (result Result, err error) {
	limit := 20 * time.Second
	if request.Action == "fetch" || request.Action == "pull" || request.Action == "push" || request.Action == "publish" {
		limit = 45 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()
	canonical, err := validateRoot(ctx, root)
	if err != nil {
		return result, err
	}
	root = canonical
	switch request.Action {
	case "stage", "unstage", "stage-hunk", "unstage-hunk", "commit", "checkout", "fetch", "pull", "push", "publish", "stash-save", "stash-apply":
		defer func() {
			status := ReadContext(parent, root)
			result.Status = &status
		}()
	}
	var path string
	if request.Path != "" {
		path, err = validatePath(root, request.Path)
		if err != nil {
			return result, err
		}
	}
	var command commandResult
	switch request.Action {
	case "refresh":
		status := ReadContext(ctx, root)
		if status.Err != "" {
			return result, errors.New(status.Err)
		}
		result.Status = &status
		return result, nil
	case "diff":
		if path == "" {
			return result, fmt.Errorf("select a file to preview")
		}
		return readDiffVersion(ctx, root, path, request.Staged, request.Combined)
	case "branches":
		result.Branches, err = readBranches(ctx, root)
		return result, err
	case "history":
		result.Commits, result.Truncated, err = readHistory(ctx, root, path)
		return result, err
	case "commit-show":
		return readCommit(ctx, root, request.Text)
	case "commit-avatar":
		result.AvatarURL, err = readCommitAvatar(ctx, root, request.Text, request.Remote)
		return result, err
	case "history-avatars":
		result.AvatarURLs, err = readHistoryAvatars(ctx, root, request.Text, path, request.Remote)
		return result, err
	case "stashes":
		result.Stashes, err = readStashes(ctx, root)
		return result, err
	case "stash-show":
		return readStash(ctx, root, request.Text)
	case "remotes":
		result.Remotes, err = readRemotes(ctx, root)
		return result, err
	case "hosting", "issues", "pull-requests", "runs", "issue", "pull-request", "comments":
		result.Hosting, err = readHosting(ctx, root, request)
		return result, err
	case "stash-save", "stash-apply":
		command, err = stashMutation(ctx, root, request)
	case "publish":
		command, err = publish(ctx, root, request)
	case "stage-hunk", "unstage-hunk":
		command, err = applyHunk(ctx, root, path, request)
	case "stage":
		paths, pathErr := changePaths(ctx, root, path)
		if pathErr != nil {
			return result, pathErr
		}
		command, err = runMutation(ctx, root, request, nil, append([]string{"add", "--all", "--"}, paths...)...)
	case "unstage":
		paths, pathErr := changePaths(ctx, root, path)
		if pathErr != nil {
			return result, pathErr
		}
		_, headErr := runGit(ctx, root, nil, true, 4096, "rev-parse", "--verify", "--quiet", "HEAD")
		if headErr == nil {
			command, err = runMutation(ctx, root, request, nil, append([]string{"reset", "--quiet", "HEAD", "--"}, paths...)...)
		} else if exitCode(headErr) == 1 {
			command, err = runMutation(ctx, root, request, nil,
				append([]string{"rm", "--cached", "--force", "-r", "--ignore-unmatch", "--"}, paths...)...)
		} else {
			err = headErr
		}
	case "commit":
		if strings.TrimSpace(request.Text) == "" || len(request.Text) > 65536 || strings.ContainsRune(request.Text, 0) {
			return result, fmt.Errorf("enter a commit message up to 64 KiB")
		}
		status := readContext(ctx, root, false)
		if status.Err != "" {
			return result, errors.New(status.Err)
		}
		if status.Conflicts > 0 {
			return result, fmt.Errorf("resolve conflicts before committing")
		}
		if status.Staged == 0 {
			return result, fmt.Errorf("stage changes before committing")
		}
		command, err = runMutation(ctx, root, request, strings.NewReader(request.Text),
			"commit", "--cleanup=verbatim", "--file=-")
	case "checkout":
		command, err = checkout(ctx, root, request)
	case "fetch":
		command, err = runMutation(ctx, root, request, nil, "fetch", "--no-recurse-submodules")
	case "pull", "push":
		remote, ref, upstreamErr := upstream(ctx, root)
		if upstreamErr != nil {
			return result, upstreamErr
		}
		if request.Action == "pull" {
			command, err = pull(ctx, root, request, remote, ref)
		} else {
			status := readContext(ctx, root, false)
			if err := checkExpected(status, request); err != nil {
				return result, err
			}
			if status.Head == "" {
				return result, fmt.Errorf("commit changes before pushing")
			}
			command, err = runMutation(ctx, root, request, nil,
				"-c", "remote."+remote+".mirror=false", "push", "--porcelain", "--no-force", "--no-follow-tags",
				"--recurse-submodules=no", "--", remote, status.Head+":"+ref)
		}
	default:
		return result, fmt.Errorf("unknown git action %q", request.Action)
	}
	result.Output = strings.TrimSpace(string(command.data))
	result.Truncated = command.truncated
	if err != nil {
		return result, err
	}
	return result, nil
}

func checkExpected(status Status, request Request) error {
	if status.Err != "" {
		return errors.New(status.Err)
	}
	if !status.Git {
		return fmt.Errorf("repository is no longer available")
	}
	if request.ExpectedBranch != "" && (status.Branch != request.ExpectedBranch ||
		status.Upstream != request.ExpectedUpstream || status.Head != request.ExpectedHead) {
		return fmt.Errorf("branch, upstream, or commit changed; refresh and review the action again")
	}
	return nil
}

func runMutation(ctx context.Context, root string, request Request, input io.Reader, args ...string) (commandResult, error) {
	if request.ExpectedBranch != "" {
		// Guards need fresh branch/index/worktree state, but never display the
		// optional line counts. Save diff processes and untracked file reads for
		// the single decorated status returned after the action.
		if err := checkExpected(readContext(ctx, root, false), request); err != nil {
			return commandResult{}, err
		}
	}
	return runGit(ctx, root, input, false, outputLimit, args...)
}

func pull(ctx context.Context, root string, request Request, remote, ref string) (commandResult, error) {
	before := readContext(ctx, root, false)
	if err := checkExpected(before, request); err != nil {
		return commandResult{}, err
	}
	if !before.Clean() {
		return commandResult{}, fmt.Errorf("the worktree must be clean before pulling; commit your changes first")
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return commandResult{}, err
	}
	temporary := "refs/feather/pull/" + hex.EncodeToString(token[:])
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		runGit(cleanup, root, nil, false, 4096, "update-ref", "--no-deref", "-d", temporary)
	}()
	if _, err := runMutation(ctx, root, request, nil, "fetch", "--no-tags", "--no-recurse-submodules", "--",
		remote, ref+":"+temporary); err != nil {
		return commandResult{}, err
	}
	fetched, err := runGit(ctx, root, nil, true, 4096, "rev-parse", "--verify", temporary+"^{commit}")
	if err != nil {
		return commandResult{}, err
	}
	after := readContext(ctx, root, false)
	if err := checkExpected(after, request); err != nil {
		return commandResult{}, err
	}
	if before.Branch != after.Branch || before.Head != after.Head || before.Upstream != after.Upstream || !after.Clean() {
		return commandResult{}, fmt.Errorf("repository changed during fetch; pull stopped before updating the worktree")
	}
	return runMutation(ctx, root, request, nil, "merge", "--ff-only", "--no-edit", "--no-autostash",
		strings.TrimSpace(string(fetched.data)))
}

func validateRoot(ctx context.Context, root string) (string, error) {
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("repository root must be an absolute path")
	}
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("repository root is unavailable: %w", err)
	}
	found, ok := Root(canonical)
	if !ok || !SameRoot(canonical, found) {
		return "", fmt.Errorf("request does not name a repository root")
	}
	result, err := runGit(ctx, canonical, nil, true, 16384, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	actual, err := filepath.EvalSymlinks(strings.TrimSpace(string(result.data)))
	if err != nil || !SameRoot(canonical, actual) {
		return "", fmt.Errorf("git worktree does not match the requested repository")
	}
	return canonical, nil
}

func validatePath(root, path string) (string, error) {
	if path == "" || strings.ContainsRune(path, 0) || strings.Contains(path, `\`) || strings.HasPrefix(path, "/") ||
		filepath.IsAbs(path) || filepath.VolumeName(path) != "" {
		return "", fmt.Errorf("invalid repository path")
	}
	if runtime.GOOS == "windows" && strings.Contains(path, ":") {
		return "", fmt.Errorf("invalid repository path")
	}
	path = strings.TrimSuffix(path, "/")
	for _, part := range strings.Split(path, "/") {
		if runtime.GOOS == "windows" {
			part = strings.TrimRight(part, " .")
		}
		if part == "" || part == "." || part == ".." || strings.EqualFold(part, ".git") {
			return "", fmt.Errorf("path must stay inside the working tree")
		}
	}
	full := filepath.Join(root, filepath.FromSlash(path))
	parent := filepath.Dir(full)
	for !SameRoot(parent, root) {
		resolved, err := filepath.EvalSymlinks(parent)
		if err == nil {
			relative, relErr := filepath.Rel(root, resolved)
			if relErr != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
				return "", fmt.Errorf("path crosses outside the working tree")
			}
			for _, part := range strings.Split(filepath.ToSlash(relative), "/") {
				if strings.EqualFold(part, ".git") {
					return "", fmt.Errorf("path crosses repository metadata")
				}
			}
			break
		}
		if !os.IsNotExist(err) {
			return "", fmt.Errorf("cannot validate repository path: %w", err)
		}
		next := filepath.Dir(parent)
		if next == parent {
			return "", fmt.Errorf("path must stay inside the working tree")
		}
		parent = next
	}
	return path, nil
}

func changePaths(ctx context.Context, root, path string) ([]string, error) {
	if path == "" {
		return []string{"."}, nil
	}
	status := readContext(ctx, root, false)
	if status.Err != "" {
		return nil, errors.New(status.Err)
	}
	paths := []string{path}
	for _, file := range status.Files {
		if file.Path == path && file.OriginalPath != "" {
			original, err := validatePath(root, file.OriginalPath)
			if err != nil {
				return nil, err
			}
			paths = append(paths, original)
			break
		}
	}
	return paths, nil
}

func readDiff(ctx context.Context, root, path string, staged bool) (Result, error) {
	return readDiffVersion(ctx, root, path, staged, false)
}

func readDiffVersion(ctx context.Context, root, path string, staged, combined bool) (Result, error) {
	status := readContext(ctx, root, false)
	if status.Err != "" {
		return Result{}, errors.New(status.Err)
	}
	paths := []string{path}
	known := false
	for _, file := range status.Files {
		if file.Path != path {
			continue
		}
		known = true
		if !staged && file.WorktreeCode == "?" {
			return untrackedDiff(root, path)
		}
		if file.OriginalPath != "" {
			original, err := validatePath(root, file.OriginalPath)
			if err != nil {
				return Result{}, err
			}
			paths = append(paths, original)
		}
		break
	}
	// Status already identifies changed tracked/untracked files. Keep the
	// index lookup for paths absent from status (clean, ignored, or missing).
	if !staged && !known {
		_, trackedErr := runGit(ctx, root, nil, true, 4096, "ls-files", "--error-unmatch", "--", path)
		if exitCode(trackedErr) == 1 {
			return untrackedDiff(root, path)
		}
		if trackedErr != nil {
			return Result{}, trackedErr
		}
	}
	args := []string{"diff", "--no-ext-diff", "--no-textconv", "--no-color", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/", "--unified=3"}
	if combined {
		if status.Head == "" {
			if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(path))); os.IsNotExist(err) {
				return Result{}, nil
			}
			return untrackedDiff(root, path)
		}
		args = append(args, "HEAD")
	} else if staged {
		args = append(args, "--cached")
	}
	args = append(args, "--")
	args = append(args, paths...)
	result, err := runGit(ctx, root, nil, true, outputLimit, args...)
	preview := Result{Diff: string(result.data), Truncated: result.truncated}
	if err == nil && !combined && !result.truncated && len(paths) == 1 && regularPatch(preview.Diff) {
		preview.PatchID = fmt.Sprintf("%x", sha256.Sum256(result.data))
	}
	return preview, err
}

// Only split ordinary text edits. Renames, mode changes, creations, deletions
// and submodules carry file-level semantics and keep their whole-file action.
func regularPatch(diff string) bool {
	header, _, ok := strings.Cut(diff, "\n@@ ")
	if !ok || strings.Contains(diff, "\ndiff --git ") {
		return false
	}
	lines := strings.Split(header, "\n")
	return len(lines) == 4 && strings.HasPrefix(lines[0], "diff --git ") &&
		strings.HasPrefix(lines[1], "index ") && (strings.HasSuffix(lines[1], " 100644") || strings.HasSuffix(lines[1], " 100755")) &&
		strings.HasPrefix(lines[2], "--- ") && strings.HasPrefix(lines[3], "+++ ")
}

func applyHunk(ctx context.Context, root, path string, request Request) (commandResult, error) {
	if path == "" || request.Number < 1 || request.Text == "" {
		return commandResult{}, fmt.Errorf("select a change in the diff")
	}
	reverse := request.Action == "unstage-hunk"
	preview, err := readDiff(ctx, root, path, reverse)
	if err != nil {
		return commandResult{}, err
	}
	// Build the patch from Git's current bytes, including original line endings.
	// The selected number is valid only within the exact diff the user reviewed.
	if preview.PatchID != request.Text {
		return commandResult{}, fmt.Errorf("the diff changed; review it again before staging or unstaging")
	}
	parts := strings.Split(preview.Diff, "\n@@ ")
	if request.Number >= len(parts) {
		return commandResult{}, fmt.Errorf("that change is no longer available")
	}
	patch := parts[0] + "\n@@ " + parts[request.Number]
	if request.Number < len(parts)-1 {
		patch += "\n"
	}
	args := []string{"apply", "--cached", "--whitespace=nowarn"}
	if reverse {
		args = append(args, "--reverse")
	}
	return runMutation(ctx, root, request, strings.NewReader(patch), args...)
}

func untrackedDiff(root, path string) (Result, error) {
	full := filepath.Join(root, filepath.FromSlash(path))
	info, err := os.Lstat(full)
	if err != nil {
		return Result{}, fmt.Errorf("cannot read file: %w", err)
	}
	mode := "100644"
	var data []byte
	if info.Mode()&os.ModeSymlink != 0 {
		target, readErr := os.Readlink(full)
		if readErr != nil {
			return Result{}, readErr
		}
		data, mode = []byte(target), "120000"
	} else {
		if !info.Mode().IsRegular() {
			return Result{}, fmt.Errorf("select a regular file to preview")
		}
		file, openErr := os.Open(full)
		if openErr != nil {
			return Result{}, openErr
		}
		defer file.Close()
		opened, statErr := file.Stat()
		if statErr != nil || !os.SameFile(info, opened) {
			return Result{}, fmt.Errorf("file changed while opening its preview")
		}
		data, err = io.ReadAll(io.LimitReader(file, outputLimit/2+1))
		if err != nil {
			return Result{}, err
		}
		if info.Mode()&0o111 != 0 {
			mode = "100755"
		}
	}
	truncated := len(data) > outputLimit/2
	if truncated {
		data = data[:outputLimit/2]
		for len(data) > 0 && !utf8.Valid(data) && data[len(data)-1] >= 0x80 {
			data = data[:len(data)-1]
		}
	}
	var diff strings.Builder
	a, b := diffPath("a/"+path), diffPath("b/"+path)
	fmt.Fprintf(&diff, "diff --git %s %s\nnew file mode %s\n", a, b, mode)
	if bytes.ContainsRune(data, 0) || !utf8.Valid(data) {
		fmt.Fprintf(&diff, "Binary files /dev/null and %s differ\n", b)
		return Result{Diff: diff.String(), Truncated: truncated}, nil
	}
	if len(data) == 0 {
		return Result{Diff: diff.String()}, nil
	}
	lines := strings.Split(string(data), "\n")
	newline := len(lines) > 0 && lines[len(lines)-1] == ""
	if newline {
		lines = lines[:len(lines)-1]
	}
	fmt.Fprintf(&diff, "--- /dev/null\n+++ %s\n@@ -0,0 +1,%d @@\n", b, len(lines))
	for _, line := range lines {
		diff.WriteByte('+')
		diff.WriteString(line)
		diff.WriteByte('\n')
	}
	if !newline && !truncated {
		diff.WriteString("\\ No newline at end of file\n")
	}
	return Result{Diff: diff.String(), Truncated: truncated}, nil
}

func diffPath(path string) string {
	if strings.ContainsAny(path, "\"\t\n\r\\") {
		return strconv.Quote(path)
	}
	return path
}

func readBranches(ctx context.Context, root string) ([]Branch, error) {
	result, err := runGit(ctx, root, nil, true, outputLimit, "for-each-ref", "--sort=refname",
		"--format=%(refname)%00%(HEAD)%00%(upstream:short)%00%(symref)", "refs/heads/", "refs/remotes/")
	if err != nil {
		return nil, err
	}
	if result.truncated {
		return nil, fmt.Errorf("branch list exceeds the output limit")
	}
	branches := []Branch{}
	for _, line := range strings.Split(strings.TrimSpace(string(result.data)), "\n") {
		fields := strings.Split(strings.TrimSuffix(line, "\r"), "\x00")
		if len(fields) != 4 || fields[0] == "" || fields[3] != "" {
			continue
		}
		remote := strings.HasPrefix(fields[0], "refs/remotes/")
		name := strings.TrimPrefix(strings.TrimPrefix(fields[0], "refs/heads/"), "refs/remotes/")
		branches = append(branches, Branch{Name: name, Current: fields[1] == "*", Remote: remote, Upstream: fields[2]})
	}
	return branches, nil
}

func checkout(ctx context.Context, root string, request Request) (commandResult, error) {
	name, create := request.Text, request.Create
	if name == "" || len(name) > 1024 || strings.HasPrefix(name, "-") || name == "HEAD" || strings.ContainsRune(name, 0) {
		return commandResult{}, fmt.Errorf("enter a valid branch name")
	}
	if _, err := runGit(ctx, root, nil, true, 4096, "check-ref-format", "refs/heads/"+name); err != nil {
		return commandResult{}, fmt.Errorf("invalid branch name")
	}
	if create {
		return runMutation(ctx, root, request, nil, "switch", "--create", name)
	}
	branches, err := readBranches(ctx, root)
	if err != nil {
		return commandResult{}, err
	}
	for _, branch := range branches {
		if branch.Name == name && !branch.Remote {
			return runMutation(ctx, root, request, nil, "switch", "--no-guess", "--", name)
		}
	}
	for _, branch := range branches {
		if branch.Name == name && branch.Remote {
			return runMutation(ctx, root, request, nil, "switch", "--track", "--no-guess", "--", "refs/remotes/"+name)
		}
	}
	return commandResult{}, fmt.Errorf("branch no longer exists")
}

func upstream(ctx context.Context, root string) (string, string, error) {
	head, err := runGit(ctx, root, nil, true, 4096, "symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		return "", "", fmt.Errorf("switch to a branch with an upstream first")
	}
	ref := strings.TrimSpace(string(head.data))
	result, err := runGit(ctx, root, nil, true, 8192, "for-each-ref",
		"--format=%(upstream:remotename)%00%(upstream:remoteref)", "--", ref)
	if err != nil {
		return "", "", err
	}
	remote, target, ok := strings.Cut(strings.TrimSpace(string(result.data)), "\x00")
	if !ok || remote == "" || remote == "." || strings.HasPrefix(remote, "-") || !strings.HasPrefix(target, "refs/heads/") {
		return "", "", fmt.Errorf("this branch has no remote upstream; configure one in the terminal first")
	}
	return remote, target, nil
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode()
	}
	return -1
}
