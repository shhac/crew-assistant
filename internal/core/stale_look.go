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

// staleLookDue reports a queued task whose work never started, that has
// waited over a day and that the PM has not looked at again. A team with no
// PM starts it as it is.
func staleLookDue(p *Project, t Task, now time.Time) bool {
	if _, ok := p.PMSeat(); !ok {
		return false
	}
	return t.Status == TaskQueued && t.LookedAt == nil && t.StartedAt.IsZero() && len(t.Revisions) == 0 &&
		!t.CreatedAt.IsZero() && now.Sub(t.CreatedAt) > StaleAfter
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
	pm, _ := p.PMSeat()
	var evidence []string
	for _, e := range r.Evidence {
		if e = text.Clip(strings.TrimSpace(e), 300); e != "" && len(evidence) < 8 {
			evidence = append(evidence, e)
		}
	}
	if staleCloseRefused(v, t, reason) == nil {
		var action PMAction
		err := applyPMAction(v, t, PolicyCloseStale, "stale:"+t.ID, &action, func() error {
			index := 0
			for _, q := range v.Tasks {
				if q.ID == t.ID {
					break
				}
				if q.ProjectID == p.ID && q.Status == TaskQueued {
					index++
				}
			}
			action = PMAction{ID: uid(), By: pm.Name, Reason: reason, At: now, Effects: PMEffects{PriorStatus: TaskQueued, PriorIndex: index, PriorTextVersion: t.TextVersion}}
			for _, e := range evidence {
				action.Evidence = append(action.Evidence, LoopSource{Kind: "evidence", ID: t.ID, At: now, Text: e})
			}
			looked(t, now)
			t.Status, t.Detail, t.UpdatedAt = TaskStopped, "Closed before it started: "+reason, now
			action.Effects.ClosedDetail = t.Detail
			t.Notes = append(t.Notes, Note{ID: uid(), By: pm.Name, Kind: RolePM, Text: staleContext(reason, evidence), At: now})
			p.listChanged()
			return nil
		})
		if err == nil {
			return "Closed “" + t.Objective + "” before it started"
		}
	}
	d := Decision{ID: uid(), Kind: DecisionStaleClose, TaskID: t.ID, ProjectID: p.ID,
		Title:          fmt.Sprintf("%s proposes closing “%s” before it starts", pm.Name, text.Clip(t.Objective, 120)),
		Context:        staleContext(reason, evidence),
		Recommendation: ChoiceCloseStale, Choices: []string{ChoiceCloseStale, ChoiceKeepStale}, Status: DecisionOpen, CreatedAt: now}
	v.Decisions = append(v.Decisions, d)
	t.DecisionID, t.UpdatedAt = d.ID, now
	t.Detail = "Waiting for you: " + pm.Name + " proposes closing it"
	recordTask(v, now, t, "decision.opened", d.Title)
	derive(v, t)
	return "Asked you whether to close “" + t.Objective + "”"
}

func staleContext(reason string, evidence []string) string {
	if len(evidence) == 0 {
		return reason
	}
	return reason + "\n\nEvidence:\n- " + strings.Join(evidence, "\n- ")
}

// staleCloseRefused is why the PM may not close t itself, whatever the
// policy: something of the owner's, or other unfinished work, rests on it.
func staleCloseRefused(v *Snapshot, t *Task, reason string) error {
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
		if q.DuplicateOf == t.ID {
			return fmt.Errorf("this task carries a duplicate request: %w", ErrConflict)
		}
		if q.Finished() || q.ID == t.ID {
			continue
		}
		if slices.Contains(q.DependsOn, t.ID) || q.StacksOn == t.ID || slices.ContainsFunc(q.Blockers, func(b Blocker) bool { return b.Task == t.ID && b.ClearedAt == nil }) {
			return fmt.Errorf("unfinished task %s waits on this task: %w", q.Label(), ErrConflict)
		}
	}
	if riskyLoopText(t.Objective + " " + strings.Join(t.Criteria, " ") + " " + reason) {
		return fmt.Errorf("P1, security, data loss or irreversible work stays with the owner: %w", ErrConflict)
	}
	return nil
}

// resolveStaleClose puts the owner's answer to the PM's proposal into
// effect: the task closes only on that choice, and any other answer sends
// it on to start, with the owner's own words kept on it as a note.
func resolveStaleClose(v *Snapshot, d *Decision, closes bool, words string, now time.Time) {
	t := task(v, d.TaskID)
	if t == nil || t.Status != TaskTriage || !t.StaleLook {
		return
	}
	t.DecisionID = ""
	if closes {
		looked(t, now)
		t.Status, t.Detail, t.UpdatedAt = TaskStopped, "Closed before it started: "+text.Clip(d.Context, 300), now
		recordTask(v, now, t, "task.stopped", "Closed before it started, as you agreed: "+t.Objective)
		derive(v, t)
		return
	}
	if words = strings.TrimSpace(words); words != "" {
		t.Notes = append(t.Notes, Note{ID: uid(), By: "You", Kind: FromOwner, Text: text.Clip(words, 2000), At: now})
	}
	release(v, t, now)
	recordTask(v, now, t, "task.triaged", "Kept, and sent on to the team: "+t.Objective)
}
