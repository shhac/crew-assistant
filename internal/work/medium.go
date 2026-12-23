package work

import (
	"context"
	"fmt"
	"strings"

	"github.com/shhac/crew-assistant/internal/core"
	"github.com/shhac/crew-assistant/internal/media"
	"github.com/shhac/crew-assistant/internal/media/gitrepo"
	"github.com/shhac/crew-assistant/internal/media/localdocs"
	"github.com/shhac/crew-assistant/internal/text"
)

// medium is what differs between kinds of work: where roles work, how a
// revision is recorded and restored, what reviewers see, and how an approved
// revision leaves.
type medium interface {
	// workspace is where roles work on t: the task's own, which no other
	// task shares.
	workspace(t core.Task) string
	env(t core.Task) []string
	// readable is what roles may read outside the workspace.
	readable() []string
	// begin readies the workspace for a task's first round and returns the
	// task with anything the medium needs to remember.
	begin(ctx context.Context, t core.Task) (core.Task, error)
	// reset restores the latest revision, or the starting point before any.
	reset(ctx context.Context, t core.Task) error
	snapshot(ctx context.Context, t core.Task, n int) (core.Revision, error)
	// publish hands a snapshot, ref, to where recorded revisions are kept,
	// under name, which is only ever created and never moved.
	publish(ctx context.Context, t core.Task, ref, name string) error
	// published is what a handoff's name holds where recorded revisions are
	// kept, or "" for nothing, and whether its snapshot can still be
	// published.
	published(ctx context.Context, t core.Task, h core.Handoff) (at string, kept bool, err error)
	// check is a checking role's own copy of revision r, never the
	// implementer's workspace. app asks, for QA that runs the app, for a
	// writable copy of the revision too, where its commands can build.
	check(ctx context.Context, t core.Task, r core.Revision, qa, app bool) (checkout, error)
	preview(ctx context.Context, t core.Task, r core.Revision) ([]media.File, error)
	// deliver makes the approved revision real and says where it went.
	deliver(ctx context.Context, t core.Task, r core.Revision) (string, error)
	// deliveryNote tells the owner what approving will do.
	deliveryNote(t core.Task) string
	// tidy removes what is kept for tasks, and only for them, once they have
	// finished, or settled: finished, with no decision open on them. With
	// strays, it also removes what an unfinished handoff left. tasks are
	// every task of the project.
	tidy(ctx context.Context, tasks []core.Task, settled func(core.Task) bool, strays bool) error
	// removeChecks deletes the copies checks were given, left behind by a
	// daemon that stopped mid-check.
	removeChecks() error
}

// checkout is one check's own copy of a revision, and how the checking role
// runs on it.
type checkout struct {
	// ref is what the copy holds, which a verdict records.
	ref string
	// workDir is where the role runs, and write whether it may write there:
	// the read-only copy itself for a reviewer, a scratch folder for QA.
	checkDir string
	workDir  string
	write    bool
	env      []string
	// read is the copy, when the role runs elsewhere, and note tells the
	// role where it is.
	read []string
	note string
	// hostedNote describes the source for run_check; note retains shell check roots.
	hostedNote string
	// tree is a writable copy of the revision in the scratch folder, when
	// QA was given one: to run the check in, or the app's commands.
	tree string
	// verify says the copy is still exactly the revision; remove deletes it.
	verify        func(context.Context) error
	remove        func()
	retainCleanup func(error, func())
}

// catcher is a medium whose work can fall behind what lands, and catch up.
// Only git work can; a document has nothing to fall behind.
type catcher interface {
	medium
	// behind reports what the task must take in before it can land, or nil.
	behind(ctx context.Context, t core.Task) (*line, error)
	// cleanMerge merges l into the task, without touching the workspace, and
	// returns the task on its new base and the merge commit, or "" when the
	// two conflict. Like a snapshot, nothing durable holds the commit until
	// a handoff publishes it.
	cleanMerge(ctx context.Context, t core.Task, l line) (core.Task, string, error)
	// resetTo puts the workspace at commit, such as a clean merge the next
	// round builds on.
	resetTo(ctx context.Context, t core.Task, commit string) error
	// conflictMerge leaves the workspace mid-merge for the implementer and
	// returns the files in conflict.
	conflictMerge(ctx context.Context, t core.Task, l line) (core.Task, []string, error)
	// files lists what a clean merge, not yet handed off, changes from the
	// task's base.
	files(ctx context.Context, t core.Task, merge string) ([]string, error)
	// alreadyLanded reports whether the revision is already where it lands.
	alreadyLanded(ctx context.Context, t core.Task, r core.Revision) (bool, error)
}

// lag is what the task must take in before it lands, with the medium that
// can take it in, if its medium can fall behind at all.
func lag(ctx context.Context, m medium, t core.Task) (catcher, *line, error) {
	c, ok := m.(catcher)
	if !ok {
		return nil, nil, nil
	}
	l, err := c.behind(ctx, t)
	return c, l, err
}

// writingCatcher is a medium that lets some lag stand until landing, but not
// always under an implementer about to write.
type writingCatcher interface {
	// behindBeforeWriting reports what the task takes in before its
	// implementer writes, or nil.
	behindBeforeWriting(ctx context.Context, t core.Task) (*line, error)
}

// lagBeforeWriting is lag for a task whose implementer is about to write.
func lagBeforeWriting(ctx context.Context, m medium, t core.Task) (catcher, *line, error) {
	c, catches := m.(catcher)
	w, ok := m.(writingCatcher)
	if !ok || !catches {
		return lag(ctx, m, t)
	}
	l, err := w.behindBeforeWriting(ctx, t)
	return c, l, err
}

// line is work a task must include before it lands: the target branch's tip
// for a push or pull request, the project's last landing for new branches, or
// commits someone else pushed to a pull request's branch.
type line struct {
	Commit, Name string
	// What says in words what moved, for the implementer and the activity log.
	What string
	// Foreign marks commits from outside the team. Merging them in is never a
	// clean catch-up that keeps an approval or carries reviews over.
	Foreign bool
	// Diverged marks a target that no longer holds where the task last joined
	// it: its history was rewritten. Catching up then replays only the task's
	// own change onto it, so nothing the target dropped comes back.
	Diverged bool
	// Required is a line a pull request takes in even when it would merge
	// cleanly: one it no longer sits on, such as a rewritten branch it was
	// stacked on, or the target once that has merged.
	Required bool
}

func (lp *Loop) mediumFor(ctx context.Context, p core.Project, playbook *core.Playbook) (medium, error) {
	if playbook == nil || playbook.Medium == core.MediumDocuments {
		docs, err := localdocs.Open(p.ScratchDirectory)
		dest := ""
		if playbook != nil {
			dest = playbook.DeliverTo
		}
		return docsMedium{docs: docs, deliverTo: dest}, err
	}
	return lp.gitMediumFor(ctx, p, playbook)
}

// gitMediumFor is the git medium, for code that needs git itself.
func (lp *Loop) gitMediumFor(ctx context.Context, p core.Project, playbook *core.Playbook) (gitMedium, error) {
	if playbook.Medium != core.MediumGit {
		return gitMedium{}, fmt.Errorf("unsupported medium %q", playbook.Medium)
	}
	repo, err := gitrepo.Open(ctx, p.ScratchDirectory, playbook.Repo, playbook.Prepare, signing[playbook.Sign])
	if err != nil {
		return gitMedium{}, err
	}
	return gitMedium{repo: repo, playbook: *playbook, landed: p.Landed, remote: lp.githubURL, way: wayFor(playbook.Land), github: lp.github}, nil
}

var signing = map[string]gitrepo.Signing{"": gitrepo.SignAsOwner, core.SignAlways: gitrepo.SignAlways, core.SignNever: gitrepo.SignNever}

func tipOf(t core.Task) string {
	if n := len(t.Revisions); n > 0 {
		return t.Revisions[n-1].Ref
	}
	return t.Base
}

func startedFrom(t core.Task) string {
	if t.From == "" || len(t.Base) < 7 {
		return "where the request started"
	}
	return t.From + " at " + text.Short(t.Base)
}

// maxSlug is the longest a branch name's slug grows.
const maxSlug = 40

// branchSlug leads with the task's Linear issue, as repositories that link
// branches to issues by name expect, within the slug's usual length.
func branchSlug(t core.Task) string {
	for _, issue := range t.LinearIssues() {
		if !core.LinearTicket(issue.Identifier) {
			continue
		}
		ticket := strings.ToLower(issue.Identifier)
		room := maxSlug - len(ticket) - 1
		if room < 8 {
			break
		}
		// A picked-up task's objective already starts with its identifier.
		objective := strings.TrimSpace(t.Objective)
		if rest, ok := strings.CutPrefix(strings.ToLower(objective), ticket); ok && (rest == "" || rest[0] < '0' || rest[0] > '9') {
			objective = rest
		}
		return ticket + "-" + slugWithin(objective, room)
	}
	return slugify(t.Objective)
}

// slugify keeps whole words, up to maxSlug characters, so a branch name never
// ends mid-word.
func slugify(text string) string { return slugWithin(text, maxSlug) }

// slugWithin keeps whole words, up to limit characters.
func slugWithin(text string, limit int) string {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
	out := ""
	for _, word := range words {
		next := word
		if out != "" {
			next = out + "-" + word
		}
		if len(next) > limit {
			break
		}
		out = next
	}
	if out == "" && len(words) > 0 {
		out = words[0][:min(len(words[0]), limit)]
	}
	if out == "" {
		return "change"
	}
	return out
}

// RevisionPreview returns what one revision holds, for the owner to read.
func (lp *Loop) RevisionPreview(ctx context.Context, projectID, taskID string, n int) ([]media.File, error) {
	_, p, t, err := lp.lookUp(ctx, projectID, taskID)
	if err != nil {
		return nil, err
	}
	for _, r := range t.Revisions {
		if r.N == n {
			m, err := lp.mediumFor(ctx, p, taskPlaybook(p, t))
			if err != nil {
				return nil, err
			}
			return m.preview(ctx, t, r)
		}
	}
	return nil, core.ErrNotFound
}
