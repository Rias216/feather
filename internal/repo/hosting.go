package repo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type HostingRemote struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type HostingResult struct {
	Name          string           `json:"name"`
	URL           string           `json:"url"`
	Remote        string           `json:"remote"`
	Supported     bool             `json:"supported"`
	Authenticated bool             `json:"authenticated"`
	Remotes       []HostingRemote  `json:"remotes"`
	Items         []HostingItem    `json:"items"`
	Item          *HostingItem     `json:"item,omitempty"`
	Total         int              `json:"total"`
	HasMore       bool             `json:"hasMore"`
	Incomplete    bool             `json:"incomplete"`
	Comments      []HostingComment `json:"comments,omitempty"`
}

type HostingComment struct {
	Author string `json:"author"`
	Body   string `json:"body"`
	Date   string `json:"date"`
	URL    string `json:"url"`
}

type HostingItem struct {
	Number    int      `json:"number"`
	Title     string   `json:"title"`
	URL       string   `json:"url"`
	State     string   `json:"state"`
	Author    string   `json:"author"`
	Updated   string   `json:"updated"`
	Labels    []string `json:"labels"`
	Assignees []string `json:"assignees"`
	Comments  int      `json:"comments"`
	Body      string   `json:"body,omitempty"`
	Branch    string   `json:"branch,omitempty"`
	Base      string   `json:"base,omitempty"`
	Added     int      `json:"added"`
	Removed   int      `json:"removed"`
	Files     int      `json:"files"`
	Event     string   `json:"event,omitempty"`
	Commit    string   `json:"commit,omitempty"`
}

var remoteRepositoryPart = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)

// Convert HTTPS, SSH and scp-style remotes to credential-free web addresses.
func remoteWebURL(raw string) string {
	if !strings.Contains(raw, "://") {
		if _, path, ok := strings.Cut(raw, ":"); ok {
			host, _, _ := strings.Cut(raw, ":")
			if at := strings.LastIndex(host, "@"); at >= 0 {
				host = host[at+1:]
			}
			raw = "https://" + host + "/" + path
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "ssh" && u.Scheme != "git") {
		return ""
	}
	parts := strings.Split(strings.Trim(strings.TrimSuffix(u.Path, ".git"), "/"), "/")
	if len(parts) < 2 {
		return ""
	}
	for _, part := range parts {
		if !remoteRepositoryPart.MatchString(part) || part == "." || part == ".." {
			return ""
		}
	}
	return "https://" + strings.ToLower(u.Hostname()) + "/" + strings.Join(parts, "/")
}

func hostingRepository(ctx context.Context, root, selected string) (*HostingResult, error) {
	remotes, err := readRemotes(ctx, root)
	if err != nil {
		return nil, err
	}
	result := &HostingResult{Remotes: []HostingRemote{}, Items: []HostingItem{}}
	for _, name := range remotes {
		remote, err := runGit(ctx, root, nil, true, 16384, "remote", "get-url", "--", name)
		if err == nil {
			result.Remotes = append(result.Remotes, HostingRemote{Name: name, URL: remoteWebURL(strings.TrimSpace(string(remote.data)))})
		}
	}
	if selected != "" {
		found := false
		for _, remote := range result.Remotes {
			found = found || remote.Name == selected
		}
		if !found {
			return result, fmt.Errorf("that remote is no longer available; refresh Repository and select a remote")
		}
	}
	if selected == "" {
		// Prefer the remote this branch actually tracks, then origin.
		if remote, err := runGit(ctx, root, nil, true, 4096, "for-each-ref", "--format=%(upstream:remotename)", "--count=1", "refs/heads/"+readContext(ctx, root, false).Branch); err == nil {
			selected = strings.TrimSpace(string(remote.data))
		}
		if selected == "" || selected == "." {
			selected = "origin"
		}
	}
	for _, remote := range result.Remotes {
		if result.Remote == "" || remote.Name == selected {
			result.Remote, result.URL = remote.Name, remote.URL
		}
		if remote.Name == selected {
			break
		}
	}
	if result.URL != "" {
		u, _ := url.Parse(result.URL)
		result.Name = strings.TrimPrefix(u.Path, "/")
		result.Supported = u.Hostname() == "github.com" && strings.Count(result.Name, "/") == 1
	}
	return result, nil
}

func githubToken(ctx context.Context, root string) string {
	for _, key := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if token := strings.TrimSpace(os.Getenv(key)); token != "" && !strings.ContainsAny(token, "\r\n") {
			return token
		}
	}
	authCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(authCtx, "gh", "auth", "token", "--hostname", "github.com")
	cmd.Env = gitEnvironment(true)
	cmd.WaitDelay = 500 * time.Millisecond
	prepareGitCommand(cmd)
	out := &limitedBuffer{limit: 32768}
	cmd.Stdout = out
	if cmd.Run() == nil && !out.truncated {
		if token := strings.TrimSpace(out.String()); token != "" && !strings.ContainsAny(token, "\r\n") {
			return token
		}
	}
	// Credential helpers may fail or be unavailable. Never forward their output
	// or errors to the UI: they can contain credentials. Prompts stay disabled.
	credential, err := runGit(authCtx, root, strings.NewReader("protocol=https\nhost=github.com\n\n"), true, 32768, "-c", "credential.useHttpPath=false", "credential", "fill")
	if err == nil && !credential.truncated {
		for _, line := range strings.Split(string(credential.data), "\n") {
			if token, ok := strings.CutPrefix(strings.TrimSuffix(line, "\r"), "password="); ok {
				return token
			}
		}
	}
	return ""
}

func githubGet(ctx context.Context, endpoint, token string, target any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com"+endpoint, nil)
	if err != nil {
		return fmt.Errorf("could not prepare the GitHub request")
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	req.Header.Set("User-Agent", "Feather")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if len(via) >= 5 || next.URL.Scheme != "https" || next.URL.Host != "api.github.com" {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	response, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach GitHub; check your connection and try again")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		switch response.StatusCode {
		case 401:
			return fmt.Errorf("GitHub sign-in expired; sign in again with gh auth login or update your Git credential")
		case 403, 429:
			if response.Header.Get("X-RateLimit-Remaining") == "0" || response.StatusCode == 429 {
				return fmt.Errorf("GitHub rate limit reached; wait a few minutes or sign in with gh auth login")
			}
			return fmt.Errorf("GitHub denied access; check your account's repository permissions")
		case 404, 422:
			return fmt.Errorf("GitHub could not find this repository or query; for private repositories, sign in with gh auth login or a Git credential with repository access")
		default:
			return fmt.Errorf("GitHub returned HTTP %d; try again shortly", response.StatusCode)
		}
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 4*1024*1024+1))
	if err != nil || len(data) > 4*1024*1024 {
		return fmt.Errorf("GitHub response was too large or interrupted; narrow your search")
	}
	if json.Unmarshal(data, target) != nil {
		return fmt.Errorf("GitHub returned an unreadable response")
	}
	return nil
}

type githubCommitAvatar struct {
	Hash   string `json:"sha"`
	Author struct {
		AvatarURL string `json:"avatar_url"`
	} `json:"author"`
}

func (commit githubCommitAvatar) avatarURL() string {
	avatar, err := url.Parse(commit.Author.AvatarURL)
	if err != nil || avatar.Scheme != "https" || avatar.User != nil ||
		!(avatar.Host == "avatars.githubusercontent.com" || avatar.Host == "github.com" && strings.HasPrefix(avatar.Path, "/images/")) {
		return ""
	}
	return avatar.String()
}

func readCommitAvatar(ctx context.Context, root, hash, remote string) (string, error) {
	if !validObjectID(hash) {
		return "", fmt.Errorf("select a commit from history")
	}
	repository, err := hostingRepository(ctx, root, remote)
	if err != nil || !repository.Supported {
		return "", err
	}
	var commit githubCommitAvatar
	if err := githubGet(ctx, "/repos/"+repository.Name+"/commits/"+hash, githubToken(ctx, root), &commit); err != nil {
		return "", err
	}
	return commit.avatarURL(), nil
}

func readHistoryAvatars(ctx context.Context, root, hash, path, remote string) (map[string]string, error) {
	if !validObjectID(hash) {
		return nil, fmt.Errorf("select a commit from history")
	}
	repository, err := hostingRepository(ctx, root, remote)
	if err != nil || !repository.Supported {
		return nil, err
	}
	base := "/repos/" + repository.Name + "/commits?"
	params := url.Values{"sha": {hash}, "per_page": {"100"}}
	if path != "" {
		params.Set("path", path)
	}
	token := githubToken(ctx, root)
	var commits []githubCommitAvatar
	if err = githubGet(ctx, base+params.Encode(), token, &commits); err != nil {
		// A local tip may not have been pushed yet. Read the tracked branch
		// when it belongs to this remote, or use the remote's default branch.
		params.Del("sha")
		if branch, ok := strings.CutPrefix(readContext(ctx, root, false).Upstream, repository.Remote+"/"); ok {
			params.Set("sha", branch)
		}
		if err = githubGet(ctx, base+params.Encode(), token, &commits); err != nil {
			return nil, err
		}
	}
	avatars := make(map[string]string, len(commits))
	for _, commit := range commits {
		avatars[commit.Hash] = commit.avatarURL()
	}
	return avatars, nil
}

type githubIssue struct {
	Number      int                      `json:"number"`
	Title       string                   `json:"title"`
	URL         string                   `json:"html_url"`
	State       string                   `json:"state"`
	Updated     string                   `json:"updated_at"`
	Body        string                   `json:"body"`
	Comments    int                      `json:"comments"`
	Draft       bool                     `json:"draft"`
	Merged      bool                     `json:"merged"`
	Added       int                      `json:"additions"`
	Removed     int                      `json:"deletions"`
	Files       int                      `json:"changed_files"`
	User        struct{ Login string }   `json:"user"`
	Labels      []struct{ Name string }  `json:"labels"`
	Assignees   []struct{ Login string } `json:"assignees"`
	PullRequest struct {
		MergedAt *string `json:"merged_at"`
	} `json:"pull_request"`
	Head struct {
		Ref string
		SHA string
	} `json:"head"`
	Base struct{ Ref string } `json:"base"`
}

func (issue githubIssue) item(detail bool) HostingItem {
	item := HostingItem{Number: issue.Number, Title: issue.Title, URL: issue.URL, State: issue.State, Author: issue.User.Login, Updated: issue.Updated, Comments: issue.Comments,
		Branch: issue.Head.Ref, Base: issue.Base.Ref, Commit: issue.Head.SHA, Added: issue.Added, Removed: issue.Removed, Files: issue.Files, Labels: []string{}, Assignees: []string{}}
	if issue.Draft && issue.State == "open" {
		item.State = "draft"
	}
	if issue.Merged || issue.PullRequest.MergedAt != nil {
		item.State = "merged"
	}
	for _, label := range issue.Labels {
		item.Labels = append(item.Labels, label.Name)
	}
	for _, user := range issue.Assignees {
		item.Assignees = append(item.Assignees, user.Login)
	}
	if detail {
		item.Body = issue.Body
	}
	return item
}

func readHosting(ctx context.Context, root string, request Request) (*HostingResult, error) {
	result, err := hostingRepository(ctx, root, request.Remote)
	if err != nil {
		return nil, err
	}
	if !result.Supported {
		if request.Action == "hosting" {
			return result, nil
		}
		return result, fmt.Errorf("issues, pull requests and CI runs need a github.com remote; local Git tools work with any repository")
	}
	token := githubToken(ctx, root)
	result.Authenticated = token != ""
	if request.Action == "hosting" {
		return result, nil
	}
	page := max(1, request.Page)
	if page > 20 || len(request.Query) > 256 {
		return result, fmt.Errorf("narrow your search to see more results")
	}
	base := "/repos/" + result.Name
	params := url.Values{"per_page": {"50"}, "page": {strconv.Itoa(page)}}
	switch request.Action {
	case "comments":
		if request.Number <= 0 {
			return result, fmt.Errorf("select an issue or pull request")
		}
		var comments []struct {
			Body string                 `json:"body"`
			Date string                 `json:"created_at"`
			URL  string                 `json:"html_url"`
			User struct{ Login string } `json:"user"`
		}
		if err = githubGet(ctx, base+"/issues/"+strconv.Itoa(request.Number)+"/comments?"+params.Encode(), token, &comments); err == nil {
			result.Comments = []HostingComment{}
			for _, comment := range comments {
				result.Comments = append(result.Comments, HostingComment{Author: comment.User.Login, Body: comment.Body, Date: comment.Date, URL: comment.URL})
			}
			result.HasMore = len(comments) == 50
		}
	case "issues", "pull-requests":
		kind := "issue"
		if request.Action == "pull-requests" {
			kind = "pr"
		}
		query := "repo:" + result.Name + " is:" + kind + " in:title,body"
		if request.State == "" || request.State == "open" {
			query += " is:open"
		} else if request.State == "closed" {
			query += " is:closed"
		} else if request.State != "all" {
			return result, fmt.Errorf("invalid issue state")
		}
		// Treat search terms as text, keeping every query scoped to this repo.
		for _, word := range strings.Fields(request.Query) {
			query += " " + strconv.Quote(strings.ReplaceAll(word, "\"", ""))
		}
		params.Set("q", query)
		params.Set("sort", "updated")
		params.Set("order", "desc")
		var response struct {
			Total      int           `json:"total_count"`
			Incomplete bool          `json:"incomplete_results"`
			Items      []githubIssue `json:"items"`
		}
		if err = githubGet(ctx, "/search/issues?"+params.Encode(), token, &response); err == nil {
			for _, issue := range response.Items {
				result.Items = append(result.Items, issue.item(false))
			}
			result.Total, result.Incomplete = response.Total, response.Incomplete
			result.HasMore = page*50 < min(response.Total, 1000)
		}
	case "issue", "pull-request":
		if request.Number <= 0 {
			return result, fmt.Errorf("select an issue or pull request")
		}
		kind := "issues"
		if request.Action == "pull-request" {
			kind = "pulls"
		}
		var issue githubIssue
		if err = githubGet(ctx, base+"/"+kind+"/"+strconv.Itoa(request.Number), token, &issue); err == nil {
			item := issue.item(true)
			result.Item = &item
		}
	case "runs":
		if request.Query != "" {
			params.Set("branch", request.Query)
		}
		if request.State != "" && request.State != "all" {
			if request.State != "failure" && request.State != "success" && request.State != "in_progress" && request.State != "queued" {
				return result, fmt.Errorf("invalid workflow state")
			}
			params.Set("status", request.State)
		}
		var response struct {
			Total int `json:"total_count"`
			Runs  []struct {
				ID         int                    `json:"id"`
				Title      string                 `json:"display_title"`
				Name       string                 `json:"name"`
				URL        string                 `json:"html_url"`
				Status     string                 `json:"status"`
				Conclusion string                 `json:"conclusion"`
				Branch     string                 `json:"head_branch"`
				SHA        string                 `json:"head_sha"`
				Event      string                 `json:"event"`
				Updated    string                 `json:"updated_at"`
				Actor      struct{ Login string } `json:"actor"`
			} `json:"workflow_runs"`
		}
		if err = githubGet(ctx, base+"/actions/runs?"+params.Encode(), token, &response); err == nil {
			for _, run := range response.Runs {
				state := run.Status
				if run.Conclusion != "" {
					state = run.Conclusion
				}
				title := run.Title
				if title == "" {
					title = run.Name
				}
				result.Items = append(result.Items, HostingItem{Number: run.ID, Title: title, URL: run.URL, State: state, Branch: run.Branch, Commit: run.SHA, Event: run.Event, Updated: run.Updated, Author: run.Actor.Login})
			}
			result.Total, result.HasMore = response.Total, page*50 < min(response.Total, 1000)
		}
	}
	return result, err
}
