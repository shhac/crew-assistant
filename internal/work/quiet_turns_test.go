package work

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shhac/crew-assistant/internal/core"
	"github.com/shhac/crew-assistant/internal/roles"
)

// hangingRunner runs its first turns as sessions that start and then report
// nothing until they are stopped.
type hangingRunner struct {
	*scriptedRunner
	hang atomic.Int32
	hung chan struct{}
}

func (r *hangingRunner) Run(ctx context.Context, spec roles.Spec) (roles.Result, error) {
	if r.hang.Add(-1) < 0 {
		return r.scriptedRunner.Run(ctx, spec)
	}
	spec.Observer.Started()
	defer spec.Observer.Ended()
	r.hung <- struct{}{}
	<-ctx.Done()
	return roles.Result{}, ctx.Err()
}

func quietNotices(t *testing.T, lp *Loop) []core.Decision {
	t.Helper()
	snap, err := lp.Core.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []core.Decision
	for _, d := range snap.Decisions {
		if d.Kind == core.DecisionQuietTurn {
			out = append(out, d)
		}
	}
	return out
}

func look(t *testing.T, lp *Loop) {
	t.Helper()
	if _, _, err := lp.pass(context.Background(), false); err != nil {
		t.Fatal(err)
	}
}

func hangingLoop(t *testing.T, hangs int32) (*Loop, core.Task, *hangingRunner, *atomic.Int64) {
	t.Helper()
	runner := &hangingRunner{scriptedRunner: &scriptedRunner{reviews: []string{pass}}, hung: make(chan struct{}, 8)}
	runner.hang.Store(hangs)
	lp, _, task := loopApp(t, runner.scriptedRunner, "")
	lp.runner = runner
	ahead := skewedClock(lp)
	t.Cleanup(func() {
		lp.jobs.cancelTask(task.ID)
		lp.jobs.wg.Wait()
	})
	look(t, lp)
	<-runner.hung
	return lp, task, runner, ahead
}

func ended(t *testing.T, lp *Loop, taskID string) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); lp.jobs.hasTask(taskID); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the turn kept running")
		}
	}
}

// A turn that runs on reporting nothing brings the owner one decision naming
// the task and seat, whose "Stop the turn" ends that turn and frees the seat
// for the step to be tried again.
func TestAQuietTurnIsNoticedOnceAndStoppedOnRequest(t *testing.T) {
	t.Parallel()
	lp, task, _, ahead := hangingLoop(t, 1)
	ctx := context.Background()
	ahead.Store(int64(core.QuietNotice - time.Minute))
	look(t, lp)
	if got := quietNotices(t, lp); len(got) != 0 {
		t.Fatalf("noticed too soon: %+v", got)
	}
	ahead.Store(int64(core.QuietNotice + time.Minute))
	look(t, lp)
	look(t, lp)
	got := quietNotices(t, lp)
	if len(got) != 1 {
		t.Fatalf("want one notice, got %+v", got)
	}
	d := got[0]
	running := taskByID(t, lp, task.ID)
	if d.Status != core.DecisionOpen || d.TaskID != task.ID || len(running.Claims) != 1 || d.Claim != running.Claims[0].Token || !strings.Contains(d.Title, task.Objective) || !strings.Contains(d.Title, running.Claims[0].Seat) || d.Recommendation != core.ChoiceStopTurn {
		t.Fatalf("notice %+v for %+v", d, running.Claims)
	}
	if running.DecisionID == d.ID {
		t.Fatal("the notice took over the task's own decision")
	}
	if _, err := lp.ResolveDecision(ctx, d.ID, core.ChoiceStopTurn, "", core.FromOwner); err != nil {
		t.Fatal(err)
	}
	ahead.Store(0)
	look(t, lp)
	ended(t, lp, task.ID)
	stopped := taskByID(t, lp, task.ID)
	if stopped.Finished() || len(stopped.Claims) != 0 {
		t.Fatalf("stopping the turn should free the seat and keep the task: %+v", stopped)
	}
	if _, err := lp.Core.UpdateTask(ctx, task.ID, func(t *core.Task, _ *core.Project) (string, error) {
		t.RetryAt = time.Time{}
		return "", nil
	}); err != nil {
		t.Fatal(err)
	}
	if again := settle(t, lp); len(again.Revisions) != 1 {
		t.Fatalf("the step was not tried again: %+v", again)
	}
	if got := quietNotices(t, lp); len(got) != 1 {
		t.Fatalf("the stopped turn was noticed again: %+v", got)
	}
}

// A notice settles itself once its turn ends without the owner.
func TestAQuietTurnNoticeSettlesWhenTheTurnEnds(t *testing.T) {
	t.Parallel()
	lp, task, _, ahead := hangingLoop(t, 1)
	ahead.Store(int64(core.QuietNotice + time.Minute))
	look(t, lp)
	if got := quietNotices(t, lp); len(got) != 1 || got[0].Status != core.DecisionOpen {
		t.Fatalf("want one open notice, got %+v", got)
	}
	lp.jobs.cancelTask(task.ID)
	ended(t, lp, task.ID)
	look(t, lp)
	if got := quietNotices(t, lp); len(got) != 1 || got[0].Status != core.DecisionResolved || got[0].Disposition != core.DispositionCompleted {
		t.Fatalf("the notice outlived its turn: %+v", got)
	}
}
