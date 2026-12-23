package core

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shhac/crew-assistant/internal/text"
)

// A task keeps its brief however long it waits. One that has waited over a
// day goes past the team's PM once before it starts, with what has landed
// and what the owner has decided since, so work already done or overtaken
// is not built again.

// StaleAfter is how long a task waits in the queue before the PM looks at
// it again as it starts.
const StaleAfter = 24 * time.Hour

// DecisionStaleClose is the PM's proposal to close a task that waited, for
// the owner to decide.
const DecisionStaleClose = "stale-close"

// PolicyCloseStale lets the PM close such a task itself. Off by default.
const PolicyCloseStale = "close_stale"

// TriageToClose is the PM proposing a task it is looking at again be
// closed as done or overtaken.
const TriageToClose = "close"

const (
	ChoiceCloseStale = "Close it"
	ChoiceKeepStale  = "Keep it"
)

// QueuedSince is when the task joined the to-do list: when it left triage,
// or, for one that never passed through triage, when it was asked for.
func (t Task) QueuedSince() time.Time {
	if t.QueuedAt != nil {
		return *t.QueuedAt
	}
	return t.CreatedAt
}

// staleLookDue reports a queued task whose work never started, that has
// waited over a day and that the PM has not looked at again. A team with no
// PM starts it as it is.
func staleLookDue(p *Project, t Task, now time.Time) bool {
	if _, ok := p.PMSeat(); !ok {
		return false
	}
	since := t.QueuedSince()
	return t.Status == TaskQueued && t.LookedAt == nil && t.StartedAt.IsZero() && len(t.Revisions) == 0 &&
		!since.IsZero() && now.Sub(since) > StaleAfter
}

// lookAgain takes a task that waited out of the queue for the PM's look,
// keeping its place in the list.
func lookAgain(v *Snapshot, p *Project, t *Task, now time.Time) {
	pm, _ := p.PMSeat()
	t.Status, t.StaleLook, t.SentOn, t.UpdatedAt = TaskTriage, true, false, now
	t.Detail = fmt.Sprintf("Queued over a day ago; %s checks it is still worth doing", pm.Name)
	p.PMDue = true
	recordTask(v, now, t, "task.look_again", fmt.Sprintf("%s checks “%s” is still worth doing before it starts", pm.Name, t.Objective))
	derive(v, t)
}

// looked ends a task's look: it has had the one it gets.
func looked(t *Task, now time.Time) {
	if t.StaleLook {
		t.StaleLook, t.LookedAt = false, &now
	}
}

// proposeClose is the PM's proposal to close a task it is looking at again.
// Under the owner's policy, and where nothing of the owner's or of other
// work rests on the task, the PM closes it; otherwise the owner decides,
// with the PM's evidence. It says what it did, or "".
func proposeClose(v *Snapshot, p *Project, t *Task, r TriageRelease, now time.Time) string {
	reason := text.Clip(strings.TrimSpace(r.Reason), 600)
	if !t.StaleLook || reason == "" {
		return ""
	}
	if d := decision(v, t.DecisionID); d != nil && d.Status == DecisionOpen {
		return ""
	}
	pm, ok := p.PMSeat()
	if !ok {
		// The seat went while its turn ran: no one stands behind the proposal.
		release(v, t, now)
		return ""
	}
	context := staleContext(reason, r.Evidence)
	if closedByPM(v, p, t, pm.Name, reason, context, now) {
		return "Closed “" + t.Objective + "” before it started"
	}
	d := Decision{ID: uid(), Kind: DecisionStaleClose, TaskID: t.ID, ProjectID: p.ID,
		Title:          fmt.Sprintf("%s proposes closing “%s” before it starts", pm.Name, text.Clip(t.Objective, 120)),
		Context:        context,
		Recommendation: ChoiceCloseStale, Choices: []string{ChoiceCloseStale, ChoiceKeepStale}, Status: DecisionOpen, CreatedAt: now}
	v.Decisions = append(v.Decisions, d)
	t.DecisionID, t.UpdatedAt = d.ID, now
	t.Detail = "Waiting for you: " + pm.Name + " proposes closing it"
	recordTask(v, now, t, "decision.opened", d.Title)
	derive(v, t)
	return "Asked you whether to close “" + t.Objective + "”"
}

// closedByPM closes t as the PM's own action where the owner's policy and
// what rests on the task allow it, and reports whether it did. Everything
// that could refuse is checked before anything changes.
func closedByPM(v *Snapshot, p *Project, t *Task, pm, reason, context string, now time.Time) bool {
	if restsOnTask(v, t) != nil || riskyLoopText(t.Objective+" "+strings.Join(t.Criteria, " ")+" "+reason) {
		return false
	}
	var action PMAction
	err := applyPMAction(v, t, PolicyCloseStale, "stale:"+t.ID, &action, func() error {
		action = PMAction{ID: uid(), By: pm, Reason: reason, At: now, Evidence: []LoopSource{{Kind: "task", ID: t.ID, At: t.UpdatedAt, Text: context}},
			Effects: PMEffects{PriorStatus: TaskQueued, PriorIndex: queuedIndex(v, t), PriorTextVersion: t.TextVersion}}
		closeStale(v, p, t, pm, RolePM, reason, context, now)
		action.Effects.ClosedDetail = t.Detail
		return nil
	})
	return err == nil && t.Status == TaskStopped
}

// closeStale stops a task that waited, leaving why on it as a note.
func closeStale(v *Snapshot, p *Project, t *Task, by, kind, reason, context string, now time.Time) {
	looked(t, now)
	t.Status, t.DecisionID, t.UpdatedAt = TaskStopped, "", now
	t.Detail = "Closed before it started: " + reason
	t.Notes = append(t.Notes, Note{ID: uid(), By: by, Kind: kind, Text: "Closed before it started. " + context, At: now})
	p.listChanged()
	derive(v, t)
}

// staleContext is the PM's reason with the evidence it named, at most
// eight items.
func staleContext(reason string, evidence []string) string {
	var kept []string
	for _, e := range evidence {
		if e = text.Clip(strings.TrimSpace(e), 300); e != "" && len(kept) < 8 {
			kept = append(kept, e)
		}
	}
	if len(kept) == 0 {
		return reason
	}
	return reason + "\n\nEvidence:\n- " + strings.Join(kept, "\n- ")
}

// queuedIndex is t's place among its project's queued tasks.
func queuedIndex(v *Snapshot, t *Task) int {
	index := 0
	for _, q := range v.Tasks {
		if q.ID == t.ID {
			break
		}
		if q.ProjectID == t.ProjectID && q.Status == TaskQueued {
			index++
		}
	}
	return index
}

// restsOnTask is why the PM may not close t itself, whatever the policy:
// something of the owner's, or other unfinished work, rests on it.
func restsOnTask(v *Snapshot, t *Task) error {
	for _, m := range t.LinkedBy {
		if overrules(m.By) {
			return fmt.Errorf("an owner link overrides this policy: %w", ErrConflict)
		}
	}
	for _, b := range t.Blockers {
		if b.ClearedAt == nil && overrules(b.By) {
			return fmt.Errorf("an owner hold overrides this policy: %w", ErrConflict)
		}
	}
	for _, q := range v.Tasks {
		// A carrier must stay open even when the requests it carries are
		// already stopped. Otherwise closing the carrier would create a chain.
		if q.DuplicateOf == t.ID {
			return fmt.Errorf("this task carries another duplicate request; keep its work open: %w", ErrConflict)
		}
		if q.Finished() || q.ID == t.ID {
			continue
		}
		waits := slices.Contains(q.DependsOn, t.ID) || q.StacksOn == t.ID
		for _, b := range q.Blockers {
			waits = waits || (b.Task == t.ID && b.ClearedAt == nil)
		}
		if waits {
			return fmt.Errorf("unfinished task %s waits on this task: %w", q.Label(), ErrConflict)
		}
	}
	return nil
}

// resolveStaleClose puts the owner's answer to the PM's proposal into
// effect: the task closes only on that choice, and any other answer sends
// it on to start, with the owner's own words kept on it as a note.
func resolveStaleClose(v *Snapshot, d *Decision, closes bool, words string, now time.Time) {
	t, p := task(v, d.TaskID), project(v, d.ProjectID)
	if t == nil || p == nil || t.Status != TaskTriage || !t.StaleLook {
		return
	}
	t.DecisionID = ""
	if closes {
		reason, _, _ := strings.Cut(d.Context, "\n")
		by := "The PM"
		if pm, ok := p.PMSeat(); ok {
			by = pm.Name
		}
		closeStale(v, p, t, by, RolePM, reason, d.Context, now)
		recordTask(v, now, t, "task.stopped", "Closed before it started, as you agreed: "+t.Objective)
		return
	}
	if words = strings.TrimSpace(words); words != "" {
		t.Notes = append(t.Notes, Note{ID: uid(), By: "You", Kind: FromOwner, Text: text.Clip(words, 2000), At: now})
	}
	release(v, t, now)
	recordTask(v, now, t, "task.triaged", "Kept, and sent on to the team: "+t.Objective)
}
