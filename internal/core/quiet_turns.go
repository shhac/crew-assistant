package core

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// DecisionQuietTurn tells the owner a turn still running has reported
// nothing for so long that it has probably stalled, and offers to stop it.
const DecisionQuietTurn = "quiet-turn"

const ChoiceStopTurn = "Stop the turn"

// QuietNotice is how long a running turn reports nothing before the owner
// hears of it, once. It is longer than the longest a project's check may
// run, during which a healthy turn reports nothing either.
const QuietNotice = 45 * time.Minute

// QuietTurnsToNotice reports a quiet turn the owner has not heard of, or a
// notice whose turn has since ended or carried on. quiet is the turns running
// now that have reported nothing for longer than QuietNotice.
func (v Snapshot) QuietTurnsToNotice(quiet []Turn) bool {
	settle, open := quietTurnNotices(&v, quiet)
	return len(settle)+len(open) > 0
}

// NoticeQuietTurns opens one decision for each quiet turn, naming its task
// and seat, and settles the notices whose turns have ended or carried on.
func (s *Service) NoticeQuietTurns(ctx context.Context, quiet []Turn) error {
	return s.store.update(ctx, func(v *Snapshot) error {
		settle, open := quietTurnNotices(v, quiet)
		at := s.now().UTC()
		for _, id := range settle {
			d := decision(v, id)
			d.Status, d.Disposition, d.ResolvedAt = DecisionResolved, DispositionCompleted, &at
			d.ResolutionReason = "It ended or carried on."
			recordOn(v, at, d.ProjectID, d.TaskID, "decision.resolved", d.Title+": "+d.ResolutionReason)
		}
		for _, d := range open {
			d.ID, d.Status, d.CreatedAt = uid(), DecisionOpen, at
			v.Decisions = append(v.Decisions, d)
			recordOn(v, at, d.ProjectID, d.TaskID, "decision.opened", d.Title)
		}
		return nil
	})
}

// quietTurnNotices is the open notices to settle, by ID, and the notices to
// open, one for each quiet turn whose step has had none.
func quietTurnNotices(v *Snapshot, quiet []Turn) (settle []string, open []Decision) {
	stillQuiet := map[string]Decision{}
	for _, turn := range quiet {
		if d, ok := quietTurnDecision(v, turn); ok {
			stillQuiet[d.Claim] = d
		}
	}
	for _, d := range v.Decisions {
		if d.Kind != DecisionQuietTurn {
			continue
		}
		if _, quiet := stillQuiet[d.Claim]; !quiet && d.Status == DecisionOpen {
			settle = append(settle, d.ID)
		}
		delete(stillQuiet, d.Claim)
	}
	for _, d := range stillQuiet {
		open = append(open, d)
	}
	slices.SortFunc(open, func(a, b Decision) int { return strings.Compare(a.Claim, b.Claim) })
	return settle, open
}

// quietTurnDecision is the notice for a quiet turn, found by the step its
// seat has claimed; a turn whose step has gone has nothing left to stop.
func quietTurnDecision(v *Snapshot, turn Turn) (Decision, bool) {
	running := func(c Claim) bool {
		return c.Seat == turn.Seat && c.Message == turn.MessageID && c.Held == "" && !c.Revoked
	}
	what, claims := "", []Claim(nil)
	if t := task(v, turn.TaskID); t != nil {
		what, claims = "“"+t.Objective+"”", t.Claims
	} else if p := project(v, turn.ProjectID); turn.TaskID == "" && p != nil {
		what, claims = "the PM's look at "+p.Title, p.Claims
	}
	i := slices.IndexFunc(claims, running)
	if i < 0 {
		return Decision{}, false
	}
	over := fmt.Sprintf("for over %d minutes", int(QuietNotice.Minutes()))
	why := fmt.Sprintf("%s's turn on %s is still running but has reported nothing %s: no reply and no finished tool call.", turn.Seat, what, over)
	if turn.Tool != "" {
		why += " It was last running " + turn.Tool + "."
	}
	why += fmt.Sprintf(" It may have stalled, and it keeps %s busy, so every task needing them waits. Stopping ends this turn only; the step is tried again.", turn.Seat)
	return Decision{ProjectID: turn.ProjectID, TaskID: turn.TaskID, Kind: DecisionQuietTurn, Claim: claims[i].Token,
		Title:   fmt.Sprintf("%s has shown no activity on %s %s", turn.Seat, what, over),
		Context: why, Recommendation: ChoiceStopTurn, Choices: []string{ChoiceStopTurn, ChoiceKeepWaiting}}, true
}
