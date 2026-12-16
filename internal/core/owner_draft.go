package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

// DraftByOwner marks a revision the owner made by hand.
const DraftByOwner = "owner"

// AdoptDraft records a change the owner made by hand as the task's next
// draft. It is checked like any other: reviewers and QA judge it, and the
// task goes on from their verdicts. approve takes it as approved by the
// owner, who has seen it: the reviewers' passes are theirs, but QA still
// runs, since a broken target costs more than one check. A decision the
// task waited on is closed, since the draft it asked about is superseded.
func (s *Service) AdoptDraft(ctx context.Context, taskID string, r Revision, approve bool, integration ...OwnerIntegration) (Task, error) {
	return s.editTaskRecord(ctx, "", taskID, func(t *Task, v *Snapshot) error {
		switch {
		case t.Delivering != nil || t.PRMergePending():
			return fmt.Errorf("reconcile the recorded merge before adopting another draft: %w", ErrConflict)
		case t.Finished():
			return fmt.Errorf("“%s” has finished: %w", t.Objective, ErrConflict)
		case len(t.Revisions) == 0:
			return fmt.Errorf("“%s” has no draft yet to change: %w", t.Objective, ErrConflict)
		case !slices.Contains([]string{TaskWriting, TaskReviewing, TaskDeciding, TaskWaiting}, t.Status):
			return fmt.Errorf("“%s” is %s; adopt a draft while it is being written, checked or waiting on you: %w", t.Objective, t.Status, ErrConflict)
		case r.Ref == "":
			return errors.New("a draft needs the commit it is")
		}
		p := project(v, t.ProjectID)
		if p == nil {
			return ErrNotFound
		}
		for _, evidence := range integration {
			if len(evidence.Requests) == 0 {
				continue
			}
			if !sameAssetRecord(*t, evidence.Expected) {
				// The draft is still adoptable; stale coverage cannot settle assets.
				continue
			}
			for i := range t.Design {
				d := &t.Design[i]
				if slices.Contains(evidence.Requests, d.ID) && !d.Open() && d.Production != nil && len(d.Production.Remaining()) == 0 {
					d.IntegrationPending, d.IntegrationSuspended = false, false
				}
			}
		}
		now := s.now().UTC()
		if d := decision(v, t.DecisionID); d != nil && d.Status == DecisionOpen {
			dismiss(v, d, now, "The owner changed the draft by hand")
		}
		r.N, r.BriefVersion, r.By, r.At = t.Revisions[len(t.Revisions)-1].N+1, p.Brief.Version, DraftByOwner, now
		t.Revisions = append(t.Revisions, r)
		if approve {
			t.Approved = r.N
			for _, reviewer := range t.RolesOf(RoleReviewer) {
				t.Verdicts = append(t.Verdicts, Verdict{Revision: r.N, Ref: r.Ref, Role: reviewer.Name, BriefVersion: p.Brief.Version, TextVersion: t.TextVersion, Outcome: VerdictPass, Summary: "The owner changed this draft by hand and approved it.", At: now})
			}
		}
		t.Status, t.DecisionID, t.ResumeStatus, t.Detail = TaskReviewing, "", "", "Checking the owner's draft"
		t.Failures, t.RetryAt, t.HeldFor = 0, time.Time{}, ""
		t.UpdatedAt = now
		recordTask(v, now, t, "task.drafted", fmt.Sprintf("The owner changed %s by hand: draft %d", t.Objective, r.N))
		derive(v, t)
		return nil
	})
}

// OwnerIntegration carries verified byte coverage and the record it was checked
// against. Adoption and settlement share the same fenced transaction.
type OwnerIntegration struct {
	Expected Task
	Requests []string
}
