package work

import (
	"context"
	"os"
	"testing"

	"github.com/shhac/crew-assistant/internal/core"
)

func TestRequirementsChangedAfterApprovalAreCheckedAgainBeforeLanding(t *testing.T) {
	t.Parallel()
	changes := map[string]func(*Loop, core.Project, core.Task) error{
		"brief": func(a *Loop, p core.Project, _ core.Task) error {
			_, err := a.Core.UpdateBrief(context.Background(), p.ID, core.BriefInput{Goal: "Thank the team for the launch", Criteria: []string{"Mentions the launch"}})
			return err
		},
		"task requirements": func(a *Loop, p core.Project, task core.Task) error {
			_, err := a.Core.EditTask(context.Background(), core.EditInput{Project: p.ID, Task: task.ID, By: core.FromOwner, Kind: core.RolePM, Add: []string{"Mentions the launch"}})
			return err
		},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			runner := &scriptedRunner{reviews: []string{pass, pass}}
			dest := t.TempDir()
			a, p, _ := loopApp(t, runner, dest)
			ctx := context.Background()
			task := settle(t, a)
			first := openDecision(t, a, task)
			if _, err := a.Core.SetLandingPaused(ctx, p.ID, true, "freeze"); err != nil {
				t.Fatal(err)
			}
			if _, err := a.Core.ChooseDecision(ctx, first.ID, choiceApprove, core.FromOwner); err != nil {
				t.Fatal(err)
			}
			task = settle(t, a)
			if task.Status != core.TaskLanding || task.Approved != 1 {
				t.Fatalf("the approved draft should wait to land: %+v", task)
			}
			if err := change(a, p, task); err != nil {
				t.Fatal(err)
			}
			if _, err := a.Core.SetLandingPaused(ctx, p.ID, false, ""); err != nil {
				t.Fatal(err)
			}
			task = settle(t, a)
			if task.Finished() || task.Approved != 0 {
				t.Fatalf("a draft approved against older requirements landed: %+v", task)
			}
			if delivered, _ := os.ReadDir(dest); len(delivered) != 0 {
				t.Fatalf("delivered %d entries nobody approved against the current requirements", len(delivered))
			}
			snap, _ := a.Core.Snapshot(ctx)
			brief := snap.Projects[0].Brief.Version
			again := openDecision(t, a, task)
			if again.ID == first.ID || again.Kind != core.DecisionDelivery || again.BriefVersion != brief || again.TextVersion != task.TextVersion {
				t.Fatalf("the owner should be asked again, against the current requirements: %+v", again)
			}
			if last := task.Verdicts[len(task.Verdicts)-1]; !task.Counts(last, brief) || last.Outcome != core.VerdictPass {
				t.Fatalf("the draft was not judged against the current requirements: %+v", last)
			}
		})
	}
}

// judgedAgain stands in for the checkers judging a draft again after a
// fixture changed its requirements, for tests about what follows landing.
func judgedAgain(task *core.Task, p *core.Project) {
	for i := range task.Verdicts {
		task.Verdicts[i].BriefVersion, task.Verdicts[i].TextVersion = p.Brief.Version, task.TextVersion
	}
}
