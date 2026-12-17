package work

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/shhac/lib-agent-harness/session"

	"github.com/shhac/crew-assistant/internal/core"
	"github.com/shhac/crew-assistant/internal/roles"
)

// askingRunner has the implementer put each of questions to a teammate in
// its first turn, as its session would, and answers for the teammate.
type askingRunner struct {
	*scriptedRunner
	to        string
	questions []string
	answer    string
	// failing fails the teammate's turn instead of answering.
	failing error

	mu      sync.Mutex
	asked   bool
	results []session.ToolResult
	offered bool
	// answering are the teammate's turns, and busy whether the teammate
	// could be given other work while the first of them ran.
	answering []roles.Spec
	whileBusy func()
}

func (r *askingRunner) Run(ctx context.Context, spec roles.Spec) (roles.Result, error) {
	if strings.Contains(spec.Prompt, askedMidTurn) {
		r.mu.Lock()
		r.answering = append(r.answering, spec)
		first := len(r.answering) == 1
		r.mu.Unlock()
		if first && r.whileBusy != nil {
			r.whileBusy()
		}
		return roles.Result{Text: r.answer}, r.failing
	}
	r.mu.Lock()
	first := spec.Write && !r.asked
	if first {
		r.asked = true
	}
	r.mu.Unlock()
	if first {
		for _, q := range r.questions {
			raw, _ := json.Marshal(map[string]string{"to": r.to, "question": q})
			result, err := spec.Handler.CallTool(ctx, session.ToolCall{Name: "ask_teammate", Arguments: raw})
			if err != nil {
				return roles.Result{}, err
			}
			r.mu.Lock()
			r.results = append(r.results, result)
			r.mu.Unlock()
		}
	}
	return r.scriptedRunner.Run(ctx, spec)
}

func askingTeam(t *testing.T, runner *askingRunner) (*Loop, core.Task) {
	t.Helper()
	runner.scriptedRunner = &scriptedRunner{reviews: []string{pass}}
	a, _, task := loopApp(t, runner.scriptedRunner, "")
	a.runner = runner
	return a, task
}

// A role puts a question to a teammate while it works and has the answer in
// that same turn: the teammate reads the asker's files as they stand,
// changes nothing, and the owner is asked nothing.
func TestARoleAsksATeammateMidTurnAndHasTheAnswer(t *testing.T) {
	t.Parallel()
	runner := &askingRunner{to: "reviewer", questions: []string{"Is a formal tone right for this note?"}, answer: "No: keep it warm and plain."}
	a, queued := askingTeam(t, runner)
	var heldMeanwhile string
	runner.whileBusy = func() {
		snap, _ := a.Core.Snapshot(context.Background())
		task, _ := findTask(snap, "", queued.ID)
		for _, c := range task.Claims {
			heldMeanwhile += c.Asking
		}
	}
	task := settle(t, a)

	if len(runner.results) != 1 || runner.results[0].IsError || !strings.Contains(runner.results[0].Content, "No: keep it warm and plain.") {
		t.Fatalf("the implementer should have the answer in its turn: %+v", runner.results)
	}
	if len(runner.answering) != 1 {
		t.Fatalf("the teammate should answer once: %d", len(runner.answering))
	}
	asked := runner.answering[0]
	if asked.Write || !strings.Contains(asked.Prompt, "Is a formal tone right for this note?") || !strings.Contains(asked.Prompt, "Thank-you note") || asked.Role != core.RoleReviewer {
		t.Fatalf("the teammate should be asked read-only, with the task and the question: write %v, role %s, %s", asked.Write, asked.Role, asked.Prompt)
	}
	for _, d := range asked.Tools {
		if d.Name == "ask_teammate" || d.Name == "edit_task" || d.Name == "add_note" {
			t.Fatalf("a teammate answering should change nothing and ask no one: %s", d.Name)
		}
	}
	if asked.Seat == "" || heldMeanwhile != asked.Seat {
		t.Fatalf("the teammate should be busy while it answers: held %q, seat %q", heldMeanwhile, asked.Seat)
	}
	if len(task.Messages) != 1 || task.Messages[0].To != asked.Seat || task.Messages[0].Status != core.MessageAnswered || task.Messages[0].Reply != "No: keep it warm and plain." {
		t.Fatalf("the exchange should be kept on the task: %+v", task.Messages)
	}
	if d := openDecision(t, a, task); d.Kind != core.DecisionDelivery || len(task.Revisions) != 1 {
		t.Fatalf("asking should cost no round and raise nothing with the owner: %s, %d drafts", d.Kind, len(task.Revisions))
	}
	for _, c := range task.Claims {
		if c.Asking != "" {
			t.Fatalf("the teammate should be free again: %+v", c)
		}
	}
	if !activityHas(t, a, "answered: No: keep it warm and plain.") {
		t.Fatal("the task's record should show the question and answer")
	}
}

// Asking is bounded: a turn can't ask itself, someone who isn't on the team,
// or more than its limit, and none of those runs a turn.
func TestAskingATeammateIsBounded(t *testing.T) {
	t.Parallel()
	t.Run("at most a few a turn", func(t *testing.T) {
		runner := &askingRunner{to: "reviewer", questions: []string{"One?", "Two?", "Three?", "Four?"}, answer: "Yes."}
		a, _ := askingTeam(t, runner)
		settle(t, a)
		if len(runner.results) != 4 || len(runner.answering) != maxAsks || !runner.results[3].IsError || !strings.Contains(runner.results[3].Content, "at most") {
			t.Fatalf("the fourth question should be refused unasked: %d answered, %+v", len(runner.answering), runner.results)
		}
	})
	for name, to := range map[string]string{"itself": "implementer", "a stranger": "Nobody"} {
		t.Run(name, func(t *testing.T) {
			runner := &askingRunner{to: to, questions: []string{"Hello?"}, answer: "Yes."}
			a, _ := askingTeam(t, runner)
			task := settle(t, a)
			if len(runner.results) != 1 || !runner.results[0].IsError || len(runner.answering) != 0 || len(task.Messages) != 0 {
				t.Fatalf("asking %s should be refused: %+v, %d turns, %+v", to, runner.results, len(runner.answering), task.Messages)
			}
		})
	}
}

// A teammate who can't answer costs the asker nothing but the answer: it is
// told so, and the teammate is free again.
func TestATeammateWhoCannotAnswerIsSaidSo(t *testing.T) {
	t.Parallel()
	for name, runner := range map[string]*askingRunner{
		"it says nothing":  {to: "reviewer", questions: []string{"Is this right?"}, answer: "  "},
		"its turn failed":  {to: "reviewer", questions: []string{"Is this right?"}, failing: errors.New("the engine stopped")},
		"it was cut short": {to: "reviewer", questions: []string{"Is this right?"}, failing: context.Canceled},
	} {
		t.Run(name, func(t *testing.T) { toldToGoOn(t, runner) })
	}
}

func toldToGoOn(t *testing.T, runner *askingRunner) {
	a, _ := askingTeam(t, runner)
	task := settle(t, a)
	for _, c := range task.Claims {
		if c.Asking != "" {
			t.Fatalf("the teammate should be free again: %+v", c)
		}
	}
	if len(runner.results) != 1 || !runner.results[0].IsError || !strings.Contains(runner.results[0].Content, "go on without them") {
		t.Fatalf("the asker should be told to go on: %+v", runner.results)
	}
	if len(task.Messages) != 1 || task.Messages[0].Status != core.MessageFailed {
		t.Fatalf("the unanswered question should be kept as failed: %+v", task.Messages)
	}
	if d := openDecision(t, a, task); d.Kind != core.DecisionDelivery {
		t.Fatalf("the task should go on to delivery: %s", d.Kind)
	}
}
