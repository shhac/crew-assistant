package core

import (
	"errors"
	"strings"
	"testing"
)

// A teammate a turn is asking is busy with the question until it is
// answered, and one busy with other work is not asked.
func TestATeammateBeingAskedIsBusyUntilItAnswers(t *testing.T) {
	s, p, a := pmWriter(t)
	finish(t, s, a.ID, TaskDeciding)
	out, _ := s.Schedule(testContext, anyone)
	if len(out) != 1 {
		t.Fatalf("deciding was not claimed: %+v", out)
	}
	token := out[0].Claim.Token
	look, _, ok, _ := s.ClaimPM(testContext, p.ID, anyone)
	if !ok {
		t.Fatal("the PM could not look")
	}
	if _, _, err := s.AskTeammateNow(testContext, p.ID, a.ID, token, "Wren", "Pim", "Which first?"); !errors.Is(err, ErrConflict) {
		t.Fatalf("asked a teammate busy with the PM's look: %v", err)
	}
	s.ReleaseProjectClaim(testContext, p.ID, look.Token)
	if _, _, err := s.AskTeammateNow(testContext, p.ID, a.ID, token, "Pim", "Pim", "Which first?"); !errors.Is(err, ErrConflict) {
		t.Fatalf("a seat asked itself: %v", err)
	}
	for _, q := range []string{"  ", strings.Repeat("x", 8*1024+1)} {
		if _, _, err := s.AskTeammateNow(testContext, p.ID, a.ID, token, "Wren", "Pim", q); err == nil {
			t.Fatal("asked nothing, or too much")
		}
	}
	if _, _, err := s.AskTeammateNow(testContext, p.ID, a.ID, "gone/1", "Wren", "Pim", "Which first?"); !errors.Is(err, ErrStale) {
		t.Fatalf("a turn with no claim left asked: %v", err)
	}
	_, pim, err := s.AskTeammateNow(testContext, p.ID, a.ID, token, "Wren", "Pim", "Which first?")
	if err != nil || pim.Name != "Pim" {
		t.Fatalf("could not ask a free teammate: %+v %v", pim, err)
	}
	if _, _, ok, _ = s.ClaimPM(testContext, p.ID, anyone); ok {
		t.Fatal("the PM looked while it was answering a teammate")
	}
	if _, _, err := s.AskTeammateNow(testContext, p.ID, a.ID, token, "Wren", "Pim", "And then?"); !errors.Is(err, ErrConflict) {
		t.Fatalf("asked a second question before the first was answered: %v", err)
	}
	if err := s.TeammateAnswered(testContext, a.ID, token, "Wren", pim, "Which first?", "The login.", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, _ = s.ClaimPM(testContext, p.ID, anyone); !ok {
		t.Fatal("the PM was still busy after answering")
	}
	snap, _ := s.Snapshot(testContext)
	task, _ := findTaskByID(snap, a.ID)
	if len(task.Messages) != 1 || task.Messages[0].Status != MessageAnswered || task.Messages[0].Reply != "The login." || task.Messages[0].From != "Wren" {
		t.Fatalf("the exchange was not kept: %+v", task.Messages)
	}
}

// A turn that lost its claim while a teammate answered frees them and keeps
// nothing; one with no claim holds no one, and a question nobody could
// answer is kept as failed.
func TestWhatIsKeptOfATeammatesAnswer(t *testing.T) {
	s, p, a := pmWriter(t)
	finish(t, s, a.ID, TaskDeciding)
	out, _ := s.Schedule(testContext, anyone)
	token := out[0].Claim.Token
	_, pim, err := s.AskTeammateNow(testContext, p.ID, a.ID, token, "Wren", "Pim", "Which first?")
	if err != nil {
		t.Fatal(err)
	}
	s.store.update(testContext, func(v *Snapshot) error {
		task(v, a.ID).claim(token).Revoked = true
		return nil
	})
	if err := s.TeammateAnswered(testContext, a.ID, token, "Wren", pim, "Which first?", "The login.", ""); err != nil {
		t.Fatal(err)
	}
	snap, _ := s.Snapshot(testContext)
	stopped, _ := findTaskByID(snap, a.ID)
	if len(stopped.Messages) != 0 || stopped.Claims[0].Asking != "" {
		t.Fatalf("a superseded turn should free its teammate and keep nothing: %+v %+v", stopped.Messages, stopped.Claims)
	}

	if _, _, err := s.AskTeammateNow(testContext, p.ID, a.ID, "", "Wren", "Pim", "Which first?"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, _ := s.ClaimPM(testContext, p.ID, anyone); !ok {
		t.Fatal("a turn with no claim held its teammate")
	}
	if err := s.TeammateAnswered(testContext, a.ID, "", "Wren", pim, "Which first?", "", "no free turn"); err != nil {
		t.Fatal(err)
	}
	if err := s.TeammateAnswered(testContext, "no-such-task", "", "Wren", pim, "Which first?", "x", ""); err != nil {
		t.Fatalf("a task that has gone should keep nothing quietly: %v", err)
	}
	snap, _ = s.Snapshot(testContext)
	failed, _ := findTaskByID(snap, a.ID)
	if len(failed.Messages) != 1 || failed.Messages[0].Status != MessageFailed || failed.Messages[0].Reply != "no free turn" || failed.Messages[0].Kind != pim.Answering() {
		t.Fatalf("the unanswered question should be kept as failed: %+v", failed.Messages)
	}
}
