package core

import (
	"errors"
	"testing"
)

// Only a task with a draft that is being written, checked or waiting on the
// owner takes a draft by hand; unapproved, it is checked by everyone.
func TestADraftByHandIsCheckedLikeAnyOther(t *testing.T) {
	s, _ := fixture(t)
	p := newProject(t, s)
	task, _ := s.QueueTask(testContext, p.ID, TaskInput{Objective: "Add Feature", Criteria: []string{"Works"}})
	if _, err := s.AdoptDraft(testContext, task.ID, Revision{Ref: "abc"}, false); !errors.Is(err, ErrConflict) {
		t.Fatalf("a task with no draft took one: %v", err)
	}
	s.UpdateTask(testContext, task.ID, func(t *Task, _ *Project) (string, error) {
		t.Status, t.Revisions = TaskReviewing, []Revision{{N: 1, Ref: "first"}}
		return "", nil
	})
	got, err := s.AdoptDraft(testContext, task.ID, Revision{Ref: "second", Summary: "By hand"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if r := got.Revisions[1]; r.N != 2 || r.By != DraftByOwner || got.Approved != 0 || len(got.Verdicts) != 0 || got.Status != TaskReviewing {
		t.Fatalf("%+v", got)
	}
	s.UpdateTask(testContext, task.ID, func(t *Task, _ *Project) (string, error) {
		t.Status = TaskLanding
		return "", nil
	})
	if _, err := s.AdoptDraft(testContext, task.ID, Revision{Ref: "third"}, false); !errors.Is(err, ErrConflict) {
		t.Fatalf("a landing task took a draft: %v", err)
	}
}

func TestOrdinaryAdoptionIgnoresEmptyIntegrationFence(t *testing.T) {
	s, current := routedDraftFixture(t)
	stale := current
	stale.TextVersion++
	got, err := s.AdoptDraft(testContext, current.ID, Revision{Ref: "owner"}, false, OwnerIntegration{Expected: stale})
	if err != nil || len(got.Revisions) != 2 {
		t.Fatal(got, err)
	}
}

func TestAnApprovedDraftByHandCountsAgainstEditedRequirements(t *testing.T) {
	s, _ := fixture(t)
	p := newProject(t, s)
	task, _ := s.QueueTask(testContext, p.ID, TaskInput{Objective: "Add Feature", Criteria: []string{"Works"}})
	s.UpdateTask(testContext, task.ID, func(t *Task, _ *Project) (string, error) {
		t.Status, t.Revisions, t.TextVersion = TaskReviewing, []Revision{{N: 1, Ref: "first"}}, 2
		t.Roles = []Role{{Name: "Writer", Kinds: []string{RoleImplementer}}, {Name: "Reviewer", Kinds: []string{RoleReviewer}}}
		return "", nil
	})
	got, err := s.AdoptDraft(testContext, task.ID, Revision{Ref: "second"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Verdicts) != 1 {
		t.Fatalf("the reviewer's pass was not recorded: %+v", got.Verdicts)
	}
	for _, v := range got.Verdicts {
		if !got.Counts(v, p.Brief.Version) {
			t.Fatalf("the owner's approval was recorded against requirements the task no longer has: %+v", v)
		}
	}
}
