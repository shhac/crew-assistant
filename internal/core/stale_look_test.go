package core

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// waited is a project with a PM and one task the PM sent on, with the clock
// moved on by how long the task then waits in the queue.
func waited(t *testing.T, wait time.Duration) (*Service, Project, Task) {
	t.Helper()
	s, _ := fixture(t)
	start := time.Now().UTC()
	s.now = func() time.Time { return start }
	p := pmProject(t, s)
	task := ask(t, s, p.ID, "Add search")
	s.now = func() time.Time { return start.Add(wait) }
	return s, p, task
}

func TestATaskThatWaitedOverADayGoesPastThePMOnceBeforeItStarts(t *testing.T) {
	s, p, queued := waited(t, StaleAfter+time.Hour)
	if _, found, err := s.NextTask(testContext); err != nil || found {
		t.Fatalf("started %v: %v", found, err)
	}
	back := taskNow(t, s, queued.ID)
	if back.Status != TaskTriage || !back.StaleLook || !strings.Contains(back.Detail, "still worth doing") {
		t.Fatalf("task %s %q, stale look %v", back.Status, back.Detail, back.StaleLook)
	}
	if _, project := queuedOrder(t, s, p.ID); !project.PMDue {
		t.Fatal("the PM was not asked to look")
	}
	if _, err := s.ApplyPM(testContext, p.ID, PMAnswer{Triage: []TriageRelease{{Task: queued.ID, To: TriageToResearch}}}); err != nil {
		t.Fatal(err)
	}
	if kept := taskNow(t, s, queued.ID); kept.Status != TaskQueued || kept.StaleLook || kept.LookedAt == nil {
		t.Fatalf("kept task %s, stale look %v, looked %v", kept.Status, kept.StaleLook, kept.LookedAt)
	}
	started, found, err := s.NextTask(testContext)
	if err != nil || !found || started.ID != queued.ID {
		t.Fatalf("started %+v %v: %v", started.ID, found, err)
	}
}

func TestATaskQueuedWithinADayStartsWithNoLook(t *testing.T) {
	s, _, queued := waited(t, StaleAfter-time.Hour)
	started, found, err := s.NextTask(testContext)
	if err != nil || !found || started.ID != queued.ID || started.StaleLook {
		t.Fatalf("started %+v %v: %v", started.ID, found, err)
	}
}

func TestATeamWithNoPMStartsATaskThatWaited(t *testing.T) {
	s, _ := fixture(t)
	start := time.Now().UTC()
	s.now = func() time.Time { return start }
	p := newProject(t, s)
	queued, err := s.QueueTask(testContext, p.ID, TaskInput{Objective: "Add search"})
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return start.Add(3 * StaleAfter) }
	if started, found, err := s.NextTask(testContext); err != nil || !found || started.ID != queued.ID {
		t.Fatalf("started %+v %v: %v", started.ID, found, err)
	}
}

func TestThePMsProposalToCloseGoesToTheOwnerWithItsEvidence(t *testing.T) {
	for name, tc := range map[string]struct {
		answer func(*Service, Decision) error
		status string
		note   string
	}{
		"closed": {func(s *Service, d Decision) error {
			_, err := s.ChooseDecision(testContext, d.ID, ChoiceCloseStale, FromOwner)
			return err
		}, TaskStopped, ""},
		"kept": {func(s *Service, d Decision) error {
			_, err := s.ChooseDecision(testContext, d.ID, ChoiceKeepStale, FromOwner)
			return err
		}, TaskQueued, ""},
		"kept in own words": {func(s *Service, d Decision) error {
			_, err := s.AnswerDecision(testContext, d.ID, "Still needed for mobile", FromOwner)
			return err
		}, TaskQueued, "Still needed for mobile"},
	} {
		t.Run(name, func(t *testing.T) {
			s, p, queued := waited(t, 2*StaleAfter)
			s.NextTask(testContext)
			propose := PMAnswer{Triage: []TriageRelease{{Task: queued.ID, To: TriageToClose, Reason: "Search already shipped.", Evidence: []string{"abc1234 feat: add search"}}}}
			if _, err := s.ApplyPM(testContext, p.ID, propose); err != nil {
				t.Fatal(err)
			}
			waiting := taskNow(t, s, queued.ID)
			snap, _ := s.Snapshot(testContext)
			d := decision(&snap, waiting.DecisionID)
			if waiting.Status != TaskTriage || d == nil || d.Kind != DecisionStaleClose || !strings.Contains(d.Context, "abc1234 feat: add search") || d.Recommendation != ChoiceCloseStale {
				t.Fatalf("task %s, decision %+v", waiting.Status, d)
			}
			// A second proposal while the owner decides asks nothing more.
			if _, err := s.ApplyPM(testContext, p.ID, propose); err != nil {
				t.Fatal(err)
			}
			if again := taskNow(t, s, queued.ID); again.DecisionID != d.ID {
				t.Fatal("the PM asked the owner twice")
			}
			if err := tc.answer(s, *d); err != nil {
				t.Fatal(err)
			}
			after := taskNow(t, s, queued.ID)
			if after.Status != tc.status || after.StaleLook || after.LookedAt == nil || after.DecisionID != "" {
				t.Fatalf("task %s, stale look %v, looked %v, decision %q", after.Status, after.StaleLook, after.LookedAt, after.DecisionID)
			}
			if tc.note != "" && (len(after.Notes) == 0 || after.Notes[len(after.Notes)-1].Text != tc.note) {
				t.Fatalf("notes %+v", after.Notes)
			}
		})
	}
}

func TestUnderTheOwnersPolicyThePMClosesATaskThatWaitedAndTheOwnerCanUndoIt(t *testing.T) {
	s, p, queued := waited(t, 2*StaleAfter)
	on := true
	if err := s.SetPMPolicy(testContext, "project", p.ID, PolicyCloseStale, &on, 0, FromOwner); err != nil {
		t.Fatal(err)
	}
	s.NextTask(testContext)
	if _, err := s.ApplyPM(testContext, p.ID, PMAnswer{Triage: []TriageRelease{{Task: queued.ID, To: TriageToClose, Reason: "Search already shipped.", Evidence: []string{"abc1234 feat: add search"}}}}); err != nil {
		t.Fatal(err)
	}
	closed := taskNow(t, s, queued.ID)
	if closed.Status != TaskStopped || len(closed.PMActions) != 1 || closed.PMActions[0].Policy != PolicyCloseStale || closed.DecisionID != "" {
		t.Fatalf("task %s, actions %+v", closed.Status, closed.PMActions)
	}
	snap, _ := s.Snapshot(testContext)
	if !slices.ContainsFunc(snap.Activity, func(a Activity) bool {
		return a.Kind == "pm.action" && strings.Contains(a.Summary, "before it started: Search already shipped.")
	}) {
		t.Fatal("the closing is not in Activity")
	}
	undone, err := s.UndoPMAction(testContext, p.ID, queued.ID, closed.PMActions[0].ID, FromOwner)
	if err != nil || undone.Status != TaskQueued {
		t.Fatalf("undone %s: %v", undone.Status, err)
	}
	// Back in the queue, it starts without another look, and is not closed again.
	if started, found, err := s.NextTask(testContext); err != nil || !found || started.ID != queued.ID {
		t.Fatalf("started %+v %v: %v", started.ID, found, err)
	}
}

func TestThePMNeverClosesWhatOtherWorkWaitsOnItself(t *testing.T) {
	s, p, queued := waited(t, 2*StaleAfter)
	on := true
	if err := s.SetPMPolicy(testContext, "project", p.ID, PolicyCloseStale, &on, 0, FromOwner); err != nil {
		t.Fatal(err)
	}
	if _, err := s.QueueTask(testContext, p.ID, TaskInput{Objective: "Search filters", DependsOn: []string{queued.ID}}); err != nil {
		t.Fatal(err)
	}
	s.NextTask(testContext)
	if _, err := s.ApplyPM(testContext, p.ID, PMAnswer{Triage: []TriageRelease{{Task: queued.ID, To: TriageToClose, Reason: "Search already shipped."}}}); err != nil {
		t.Fatal(err)
	}
	if waiting := taskNow(t, s, queued.ID); waiting.Status != TaskTriage || waiting.DecisionID == "" {
		t.Fatalf("task %s, decision %q", waiting.Status, waiting.DecisionID)
	}
}

func TestTimeInTriageDoesNotCountAsWaitingInTheQueue(t *testing.T) {
	s, _ := fixture(t)
	start := time.Now().UTC()
	s.now = func() time.Time { return start }
	p := pmProject(t, s)
	asked, err := s.QueueTask(testContext, p.ID, TaskInput{Objective: "Add search"})
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return start.Add(StaleAfter + time.Hour) }
	if _, err := s.ApplyPM(testContext, p.ID, PMAnswer{Triage: []TriageRelease{{Task: asked.ID, To: TriageToResearch}}}); err != nil {
		t.Fatal(err)
	}
	if started, found, err := s.NextTask(testContext); err != nil || !found || started.ID != asked.ID {
		t.Fatalf("started %+v %v: %v", started.ID, found, err)
	}
}

func TestAProposalToCloseFromAPMNoLongerOnTheTeamSendsTheTaskOn(t *testing.T) {
	s, p, queued := waited(t, 2*StaleAfter)
	on := true
	if err := s.SetPMPolicy(testContext, "project", p.ID, PolicyCloseStale, &on, 0, FromOwner); err != nil {
		t.Fatal(err)
	}
	s.NextTask(testContext)
	playbook := *p.Playbook
	playbook.Roles = slices.DeleteFunc(slices.Clone(playbook.Roles), func(r Role) bool { return r.Holds(RolePM) })
	if _, err := s.SetPlaybook(testContext, p.ID, playbook); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyPM(testContext, p.ID, PMAnswer{Triage: []TriageRelease{{Task: queued.ID, To: TriageToClose, Reason: "Search already shipped."}}}); err != nil {
		t.Fatal(err)
	}
	if after := taskNow(t, s, queued.ID); after.Status != TaskQueued || after.DecisionID != "" || after.LookedAt == nil {
		t.Fatalf("task %s, decision %q, looked %v", after.Status, after.DecisionID, after.LookedAt)
	}
}
