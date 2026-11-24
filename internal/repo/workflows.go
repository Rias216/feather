package repo

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

type Commit struct {
	Hash      string `json:"hash"`
	Short     string `json:"short"`
	Subject   string `json:"subject"`
	Author    string `json:"author"`
	Date      string `json:"date"`
	Refs      string `json:"refs"`
	AvatarURL string `json:"avatarUrl,omitempty"`
}

type Stash struct {
	Hash    string `json:"hash"`
	Ref     string `json:"ref"`
	Message string `json:"message"`
	Date    string `json:"date"`
}

func readHistory(ctx context.Context, root, path string) ([]Commit, bool, error) {
	commits := []Commit{}
	status := readContext(ctx, root, false)
	if status.Err != "" {
		return nil, false, fmt.Errorf("%s", status.Err)
	}
	if status.Head == "" {
		return commits, false, nil
	}
	args := []string{"log", "-n", "101", "--date=iso-strict", "--format=%H%x00%h%x00%s%x00%an%x00%aI%x00%D%x00%ae"}
	if path != "" {
		args = append(args, "--follow", "HEAD", "--", path)
	} else {
		args = append(args, "HEAD", "--")
	}
	result, err := runGit(ctx, root, nil, true, outputLimit, args...)
	if err != nil {
		return nil, false, err
	}
	for _, line := range strings.Split(strings.TrimSpace(string(result.data)), "\n") {
		fields := strings.Split(strings.TrimSuffix(line, "\r"), "\x00")
		if len(fields) != 7 {
			continue
		}
		commits = append(commits, Commit{
			Hash: fields[0], Short: fields[1], Subject: fields[2], Author: fields[3],
			Date: fields[4], Refs: fields[5], AvatarURL: noreplyAvatar(fields[6]),
		})
	}
	truncated := result.truncated || len(commits) > 100
	if len(commits) > 100 {
		commits = commits[:100]
	}
	return commits, truncated, nil
}

func noreplyAvatar(email string) string {
	local, github := strings.CutSuffix(strings.ToLower(email), "@users.noreply.github.com")
	id, login, found := strings.Cut(local, "+")
	if !github || !found || login == "" {
		return ""
	}
	account, err := strconv.ParseUint(id, 10, 64)
	if err != nil || account == 0 {
		return ""
	}
	return fmt.Sprintf("https://avatars.githubusercontent.com/u/%d?v=4", account)
}

func validObjectID(value string) bool {
	if len(value) != 40 && len(value) != 64 {
		return false
	}
	for _, r := range value {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

func readCommit(ctx context.Context, root, hash string) (Result, error) {
	if !validObjectID(hash) {
		return Result{}, fmt.Errorf("select a commit from history")
	}
	result, err := runGit(ctx, root, nil, true, outputLimit, "show", "--format=fuller", "--stat", "--patch", "--first-parent", "--no-ext-diff", "--no-textconv", "--no-color", hash, "--")
	return Result{Diff: string(result.data), Truncated: result.truncated}, err
}

func readStashes(ctx context.Context, root string) ([]Stash, error) {
	result, err := runGit(ctx, root, nil, true, outputLimit, "stash", "list", "--format=%H%x00%gd%x00%gs%x00%aI")
	if err != nil {
		return nil, err
	}
	if result.truncated {
		return nil, fmt.Errorf("stash list exceeds the output limit")
	}
	stashes := []Stash{}
	for _, line := range strings.Split(strings.TrimSpace(string(result.data)), "\n") {
		fields := strings.Split(strings.TrimSuffix(line, "\r"), "\x00")
		if len(fields) == 4 {
			stashes = append(stashes, Stash{Hash: fields[0], Ref: fields[1], Message: fields[2], Date: fields[3]})
		}
	}
	return stashes, nil
}

func validateStash(ctx context.Context, root, hash string) error {
	if !validObjectID(hash) {
		return fmt.Errorf("select a saved stash")
	}
	stashes, err := readStashes(ctx, root)
	if err != nil {
		return err
	}
	for _, stash := range stashes {
		if stash.Hash == hash {
			return nil
		}
	}
	return fmt.Errorf("that stash is no longer available; refresh the stash list")
}

func readStash(ctx context.Context, root, hash string) (Result, error) {
	if err := validateStash(ctx, root, hash); err != nil {
		return Result{}, err
	}
	result, err := runGit(ctx, root, nil, true, outputLimit, "stash", "show", "--patch", "--include-untracked", "--no-ext-diff", "--no-textconv", "--no-color", hash)
	return Result{Diff: string(result.data), Truncated: result.truncated}, err
}

func stashMutation(ctx context.Context, root string, request Request) (commandResult, error) {
	status := readContext(ctx, root, false)
	if err := checkExpected(status, request); err != nil {
		return commandResult{}, err
	}
	if status.Conflicts > 0 {
		return commandResult{}, fmt.Errorf("resolve conflicts before using stashes")
	}
	if request.Action == "stash-save" {
		if status.Head == "" {
			return commandResult{}, fmt.Errorf("create an initial commit before saving a stash")
		}
		if status.Clean() {
			return commandResult{}, fmt.Errorf("there are no changes to stash")
		}
		message := strings.TrimSpace(request.Text)
		if len(message) > 4096 || strings.ContainsRune(message, 0) {
			return commandResult{}, fmt.Errorf("stash message must be under 4 KiB")
		}
		if message == "" {
			message = "Saved from Feather"
		}
		// Stash constructs internal magic pathspecs for its untracked-file cleanup.
		// No caller paths are accepted here, so reset the global literal mode for
		// this command only; otherwise Git saves but leaves untracked files behind.
		return runMutation(ctx, root, request, nil, "--no-literal-pathspecs", "stash", "push", "--include-untracked", "--message", message)
	}
	if !status.Clean() {
		return commandResult{}, fmt.Errorf("commit or stash current changes before applying a stash")
	}
	if err := validateStash(ctx, root, request.Text); err != nil {
		return commandResult{}, err
	}
	// Applying keeps the saved copy, including when conflicts need resolution.
	return runMutation(ctx, root, request, nil, "--no-literal-pathspecs", "stash", "apply", "--index", request.Text)
}

func readRemotes(ctx context.Context, root string) ([]string, error) {
	result, err := runGit(ctx, root, nil, true, outputLimit, "remote")
	if err != nil {
		return nil, err
	}
	if result.truncated {
		return nil, fmt.Errorf("remote list exceeds the output limit")
	}
	remotes := []string{}
	for _, name := range strings.Split(strings.TrimSpace(string(result.data)), "\n") {
		if name = strings.TrimSpace(name); name != "" {
			remotes = append(remotes, name)
		}
	}
	return remotes, nil
}

func publish(ctx context.Context, root string, request Request) (commandResult, error) {
	status := readContext(ctx, root, false)
	if err := checkExpected(status, request); err != nil {
		return commandResult{}, err
	}
	if status.Head == "" {
		return commandResult{}, fmt.Errorf("create a commit before publishing")
	}
	if status.Upstream != "" {
		return commandResult{}, fmt.Errorf("this branch already has an upstream; use Push")
	}
	branch, err := runGit(ctx, root, nil, true, 4096, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return commandResult{}, fmt.Errorf("switch to a local branch before publishing")
	}
	name := strings.TrimSpace(string(branch.data))
	remotes, err := readRemotes(ctx, root)
	if err != nil {
		return commandResult{}, err
	}
	found := false
	for _, remote := range remotes {
		if remote == request.Remote {
			found = true
			break
		}
	}
	if !found {
		return commandResult{}, fmt.Errorf("select an existing remote")
	}
	return runMutation(ctx, root, request, nil, "-c", "remote."+request.Remote+".mirror=false", "push", "--porcelain", "--no-force", "--no-follow-tags", "--recurse-submodules=no", "--set-upstream", "--", request.Remote, "refs/heads/"+name+":refs/heads/"+name)
}
