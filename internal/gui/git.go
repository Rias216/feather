package gui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Rias216/feather/internal/core"
	"github.com/Rias216/feather/internal/repo"
)

type gitExecutor func(context.Context, string, repo.Request) (repo.Result, error)

type gitIdentity struct {
	ID        string
	Root      string
	Directory string
	Checked   time.Time
}

// Display metadata may reuse repository discovery for a second. Git actions
// still call gitSessionID and repo.Root directly when validating their target.
func (b *bridge) gitDisplaySessionID(s *core.Session) string {
	if identity, ok := b.gitSessions[s]; ok && identity.Directory == s.Workspace().Path && time.Since(identity.Checked) < time.Second {
		return identity.ID
	}
	return b.gitSessionID(s)
}

type gitJob struct {
	Message inbound
	Owner   *core.Session
}

func (b *bridge) gitSessionID(s *core.Session) string {
	if b.gitSessions == nil {
		b.gitSessions = map[*core.Session]gitIdentity{}
	}
	directory := s.Workspace().Path
	root, _ := repo.Root(directory)
	identity, ok := b.gitSessions[s]
	if !ok || identity.Directory != directory || identity.Root != root {
		for previous := range b.gitSessions {
			found := false
			for _, current := range b.sessions.All() {
				if current == previous {
					found = true
					break
				}
			}
			if !found {
				delete(b.gitSessions, previous)
			}
		}
		b.gitNext++
		identity = gitIdentity{ID: strconv.FormatUint(b.gitNext, 10), Root: root, Directory: directory}
	}
	identity.Checked = time.Now()
	b.gitSessions[s] = identity
	return identity.ID
}

func gitReply(msg inbound, message string) map[string]any {
	return map[string]any{
		"requestId": msg.RequestID, "action": msg.Action, "root": msg.Root, "session": msg.Session,
		"ok": message == "", "error": message,
	}
}

func (b *bridge) queueGit(msg inbound) {
	if strings.TrimSpace(msg.RequestID) == "" || len(msg.RequestID) > 128 ||
		len(msg.Root) > 32768 || len(msg.Path) > 32768 || len(msg.Text) > 65536 || len(msg.Session) > 128 ||
		len(msg.Action) > 64 || len(msg.Remote) > 2048 || len(msg.ExpectedBranch) > 1024 || len(msg.ExpectedUpstream) > 2048 || len(msg.ExpectedHead) > 128 {
		b.emit("feather:git", gitReply(msg, "invalid git request"))
		return
	}
	if len(msg.Query) > 256 || len(msg.State) > 32 || msg.Page < 0 || msg.Page > 1000 || msg.Number < 0 {
		b.emit("feather:git", gitReply(msg, "invalid repository query"))
		return
	}
	avatarLookup := msg.Action == "commit-avatar" || msg.Action == "history-avatars"
	readOnly := avatarLookup || msg.Action == "refresh" || msg.Action == "diff" || msg.Action == "branches" || msg.Action == "history" || msg.Action == "commit-show" || msg.Action == "stashes" || msg.Action == "stash-show" || msg.Action == "remotes" ||
		msg.Action == "hosting" || msg.Action == "issues" || msg.Action == "pull-requests" || msg.Action == "runs" || msg.Action == "issue" || msg.Action == "pull-request" || msg.Action == "comments"
	if !readOnly && msg.ExpectedBranch == "" {
		b.emit("feather:git", gitReply(msg, "refresh the repository before making changes"))
		return
	}
	job := gitJob{Message: msg, Owner: b.session()}
	if !b.gitJobCurrent(job) {
		b.emit("feather:git", gitReply(msg, "repository or session changed; refresh and try again"))
		return
	}
	if b.gitQueue == nil {
		b.gitContext, b.gitCancel = context.WithCancel(context.Background())
		b.gitQueue = make(chan gitJob, 16)
		// Optional profile lookups must not hold up local Git jobs.
		b.avatarQueue = make(chan gitJob, 1)
		b.gitDone = make(chan struct{})
		go func(ctx context.Context, queue, avatars <-chan gitJob, done chan<- struct{}) {
			defer close(done)
			avatarDone := make(chan struct{})
			go func() {
				defer close(avatarDone)
				b.gitLoop(ctx, avatars)
			}()
			b.gitLoop(ctx, queue)
			<-avatarDone
		}(b.gitContext, b.gitQueue, b.avatarQueue, b.gitDone)
	}
	queue := b.gitQueue
	if avatarLookup {
		queue = b.avatarQueue
	}
	select {
	case queue <- job:
	default:
		b.emit("feather:git", gitReply(msg, "git queue is full"))
	}
}

func (b *bridge) gitJobCurrent(job gitJob) bool {
	if b.session() != job.Owner || b.gitSessionID(job.Owner) != job.Message.Session {
		return false
	}
	root, ok := repo.Root(job.Owner.Workspace().Path)
	return ok && repo.SameRoot(root, job.Message.Root)
}

func (b *bridge) gitLoop(ctx context.Context, queue <-chan gitJob) {
	for {
		select {
		case <-ctx.Done():
			return
		case job, ok := <-queue:
			if !ok {
				return
			}
			valid := make(chan bool, 1)
			if !b.gitCommand(ctx, func() { valid <- b.gitJobCurrent(job) }) {
				return
			}
			var current bool
			select {
			case <-ctx.Done():
				return
			case current = <-valid:
			}
			var result repo.Result
			var err error
			if !current {
				err = fmt.Errorf("repository or session changed; refresh and try again")
			} else {
				execute := b.gitExecute
				if execute == nil {
					execute = repo.Execute
				}
				msg := job.Message
				result, err = execute(ctx, msg.Root, repo.Request{
					Action: msg.Action, Path: msg.Path, Staged: msg.Staged, Text: msg.Text, Create: msg.Create,
					Combined: msg.Combined, Remote: msg.Remote,
					ExpectedBranch: msg.ExpectedBranch, ExpectedUpstream: msg.ExpectedUpstream, ExpectedHead: msg.ExpectedHead,
					Query: msg.Query, State: msg.State, Page: msg.Page, Number: msg.Number,
				})
			}
			if !b.gitCommand(ctx, func() { b.completeGit(job, result, err) }) {
				return
			}
		}
	}
}

func (b *bridge) gitCommand(ctx context.Context, command func()) bool {
	select {
	case <-ctx.Done():
		return false
	case b.commands <- command:
		return true
	}
}

func (b *bridge) completeGit(job gitJob, result repo.Result, err error) {
	response := gitReply(job.Message, fmtError(err))
	response["diff"] = result.Diff
	response["patchID"] = result.PatchID
	response["truncated"] = result.Truncated
	response["output"] = result.Output
	if result.Hosting != nil {
		response["hosting"] = result.Hosting
	}
	if result.Branches != nil {
		response["branches"] = result.Branches
	}
	if result.Commits != nil {
		response["commits"] = result.Commits
	}
	if result.AvatarURL != "" {
		response["avatarUrl"] = result.AvatarURL
	}
	if result.AvatarURLs != nil {
		response["avatarUrls"] = result.AvatarURLs
	}
	if result.Stashes != nil {
		response["stashes"] = result.Stashes
	}
	if result.Remotes != nil {
		response["remotes"] = result.Remotes
	}
	if result.Status != nil {
		b.sessions.SetRepoStatus(*result.Status)
		status := repoState(*result.Status)
		status.Session = job.Message.Session
		response["repo"] = status
	}
	b.emit("feather:git", response)
}

func (b *bridge) stopGit() {
	if b.gitCancel != nil {
		b.gitCancel()
		if b.gitDone != nil {
			select {
			case <-b.gitDone:
			case <-time.After(6 * time.Second):
			}
		}
	}
}
