package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shhac/crew-assistant/internal/text"
)

// AskTeammateNow has the turn holding token on a task put a question to a
// teammate, named by seat or by role, who answers while the turn waits. It
// keeps the teammate's person busy until TeammateAnswered, and refuses one
// who is busy with other work. A turn with no claim, which has no token,
// holds no one. It gives the task as it stood and the seat asked.
func (s *Service) AskTeammateNow(ctx context.Context, projectID, taskID, token, from, to, question string) (Task, Role, error) {
	question = strings.TrimSpace(question)
	if question == "" || len(question) > 8*1024 {
		return Task{}, Role{}, errors.New("a question is required and must be at most 8 KiB")
	}
	var asked Role
	t, err := s.editTaskRecord(ctx, projectID, taskID, func(t *Task, v *Snapshot) error {
		role, err := addressee(t.Roles, to)
		if err != nil {
			return err
		}
		if strings.EqualFold(role.Name, from) {
			return fmt.Errorf("%s can't ask itself: %w", from, ErrConflict)
		}
		asked = role
		if token == "" {
			return nil
		}
		return holdAsked(v, t, token, role.Name)
	})
	return t, asked, err
}

// holdAsked keeps seat busy with the question the turn holding token asks.
func holdAsked(v *Snapshot, t *Task, token, seat string) error {
	c := t.claim(token)
	if c == nil || c.Revoked {
		return fmt.Errorf("%s: %w", token, ErrStale)
	}
	if c.Asking != "" {
		return fmt.Errorf("%s is still answering; ask one teammate at a time: %w", c.Asking, ErrConflict)
	}
	r, team := seatRole(v, t.ProjectID, t.Roles, seat)
	if _, busy := busyPeople(v)[personKey(t.ProjectID, team, r)]; busy {
		return fmt.Errorf("%s is busy with other work right now: %w", seat, ErrConflict)
	}
	c.Asking = seat
	return nil
}

// freeAsked frees the teammate the turn holding token asked, and reports
// whether that turn may still change the task.
func freeAsked(t *Task, token string) bool {
	if token == "" {
		return true
	}
	c := t.claim(token)
	if c == nil {
		return false
	}
	c.Asking = ""
	return !c.Revoked
}

// TeammateAnswered frees the teammate a turn asked, and keeps the question
// with its answer, or with why there was none, on the task. A turn whose
// claim has gone since frees the teammate and keeps nothing.
func (s *Service) TeammateAnswered(ctx context.Context, taskID, token, from string, to Role, question, reply, failure string) error {
	_, err := s.editTaskRecord(ctx, "", taskID, func(t *Task, v *Snapshot) error {
		if !freeAsked(t, token) {
			return nil
		}
		now := s.now().UTC()
		m, event, said := teammateExchange(t.Objective, from, to, question, reply, failure, now)
		t.Messages = append(t.Messages, m)
		t.UpdatedAt = now
		recordTask(v, now, t, event, said)
		return nil
	})
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// teammateExchange is a question one teammate put to another as the task
// keeps it, and the event that records it.
func teammateExchange(objective, from string, to Role, question, reply, failure string, now time.Time) (m TeamMessage, event, said string) {
	m = TeamMessage{ID: uid(), To: to.Name, Kind: to.Answering(), From: from, Text: strings.TrimSpace(question), At: now, AnsweredAt: now}
	if failure != "" {
		m.Status, m.Reply = MessageFailed, text.Clip(failure, 1000)
		return m, "task.message_failed", fmt.Sprintf("%s asked %s about %s, who could not answer: %s", from, to.Name, objective, text.Clip(question, 200))
	}
	m.Status, m.Reply = MessageAnswered, text.Clip(reply, 2000)
	return m, "task.message_answered", fmt.Sprintf("%s asked %s about %s: %s. %s answered: %s", from, to.Name, objective, text.Clip(question, 200), to.Name, text.Clip(reply, 200))
}
