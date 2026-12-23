package work

import (
	"context"
	"strings"
	"testing"

	"github.com/shhac/crew-assistant/internal/core"
)

func checked(summary string) string {
	return "```json\n" + `{"outcome":"pass","summary":"` + summary + `","findings":[],"question":""}` + "\n```"
}

// unreachedWithQA is a code team with QA whose implementer says it can't
// check one of the task's requirements from its sandbox. QA answers every
// turn with qaSays.
func unreachedWithQA(t *testing.T, qaSays string) (*Loop, *appRunner, core.Task) {
	t.Helper()
	runner := &appRunner{codeRunner: codeRunner{scriptedRunner: scriptedRunner{reviews: []string{pass}}}, qaReply: checked(qaSays)}
	runner.ending = func(int) string {
		return "\n```owner-step\n[{\"requirement\": \"it opens in a browser\", \"why\": \"There is no browser in my sandbox.\"}]\n```"
	}
	a, p := qaTeam(t, runner, "claude", core.Browser{On: true}, &testRecipe)
	task, err := a.Core.QueueTask(context.Background(), p.ID, core.TaskInput{Objective: "Add Feature", Criteria: []string{"It opens in a browser"}})
	if err != nil {
		t.Fatal(err)
	}
	return a, runner, settleCode(t, a, task.ID)
}

func askedTurns(runner *appRunner) int {
	n := 0
	for _, spec := range runner.qa {
		if strings.Contains(spec.Prompt, "I couldn't check these requirements from my sandbox") && strings.Contains(spec.Prompt, "It opens in a browser") && strings.Contains(spec.Prompt, "There is no browser in my sandbox.") && strings.Contains(spec.Prompt, "on your team, asked you") {
			n++
		}
	}
	return n
}

// What the implementer can't check from its sandbox goes to the teammate who
// can reach more before it goes to the owner: QA checks it and the task goes
// on, and the owner hears of it only when QA can't check it either.
func TestATeammateChecksWhatTheImplementerCouldNotReach(t *testing.T) {
	t.Parallel()
	t.Run("QA checks it", func(t *testing.T) {
		a, runner, task := unreachedWithQA(t, "Opened it in the browser and it shows.")
		d := openDecision(t, a, task)
		if d.Kind != core.DecisionDelivery || len(task.Unreachable) != 0 || len(task.Revisions) != 1 {
			t.Fatalf("QA's check should settle it without the owner: %s, %+v, %d drafts", d.Kind, task.Unreachable, len(task.Revisions))
		}
		if len(task.Messages) != 1 || task.Messages[0].To != "Quinn" || task.Messages[0].From == core.FromOwner || task.Messages[0].Status != core.MessageAnswered {
			t.Fatalf("the implementer should have asked Quinn once: %+v", task.Messages)
		}
		if len(runner.qa) != 2 || askedTurns(runner) != 1 {
			t.Fatalf("Quinn should check the draft, then be asked once with the requirement and why: %d turns, %d asked", len(runner.qa), askedTurns(runner))
		}
		if !activityHas(t, a, "Quinn checked what") {
			t.Fatal("the task's record should say who checked it")
		}
	})
	t.Run("QA can't check it either", func(t *testing.T) {
		a, runner, task := unreachedWithQA(t, "CANNOT CHECK: it opens in a browser. Mine would not start.")
		d := openDecision(t, a, task)
		if d.Kind != core.DecisionEscalation || d.OwnerStep == nil || !strings.Contains(d.Context, "Quinn, asked to check it, couldn't either") {
			t.Fatalf("what QA can't check either should come to the owner with its words: %+v", d)
		}
		if askedTurns(runner) != 1 {
			t.Fatalf("Quinn should be asked only once: %d", askedTurns(runner))
		}
	})
}

// A classification that quotes a reviewer's unclassified finding without its
// id answers that finding, so it is never raised with the owner as something
// the implementer can't reach.
func TestAClassificationQuotingAReviewFindingAnswersIt(t *testing.T) {
	t.Parallel()
	no := false
	task := core.Task{Revisions: []core.Revision{{N: 1}}, Unreachable: []core.Unreachable{{ID: "review-1", Source: "review", Finding: "Reject trailing slashes", Criterion: "5 — the check fails on a missing file", Revision: 1}}}
	bound := bindWriterReports(core.Project{}, task, []core.Unreachable{{Criterion: "5 — the check fails on a missing file", Why: "Classification correction: code work.", AssetCreation: &no, Revision: 1}})
	if bound[0].ID != "review-1" || bound[0].Source != "review" {
		t.Fatalf("the classification should answer the reviewer's finding: %+v", bound[0])
	}
	task.Unreachable = core.MergeReports(task.Unreachable, bound)
	if len(task.Unreachable) != 1 || len(task.Pending(1)) != 0 {
		t.Fatalf("nothing should be left for the owner: %+v", task.Unreachable)
	}
	unrelated := bindWriterReports(core.Project{}, task, []core.Unreachable{{Criterion: "It opens in a browser", AssetCreation: &no, Revision: 1}})
	if unrelated[0].Source != "" {
		t.Fatalf("a report of its own stays the implementer's: %+v", unrelated[0])
	}
}

// QA can check a draft, not do the implementer's work: asked about work that
// was never done, it is told to hand it on rather than report on the rest.
func TestATeammateIsToldToHandOnWorkThatWasNotDone(t *testing.T) {
	q := teammateQuestion([]core.Unreachable{{Criterion: "Merge main in", Why: "no remote"}})
	if !strings.Contains(q, "work that hasn't been done rather than something to check, write "+cannotCheck) {
		t.Fatal(q)
	}
}
