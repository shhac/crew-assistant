package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/shhac/crew-assistant/internal/text"
)

// DesignRequest is one hand-off to the designer: who handed the task over,
// from which step, what it asked, and the input that came back. The task
// returns to that step with the input, which is kept here so everyone who
// works on the task afterwards reads the same words.
type DesignRequest struct {
	// Pending is the active obligation; suspended retains an unintegrated
	// hand-back while linked requirements are inactive. Both false is settled.
	IntegrationPending   bool          `json:"integration_pending,omitempty"`
	IntegrationSuspended bool          `json:"integration_suspended,omitempty"`
	ID                   string        `json:"id"`
	Production           *Production   `json:"production,omitempty"`
	Requirements         []string      `json:"requirements,omitempty"`
	AssetReports         []Unreachable `json:"asset_reports,omitempty"`
	// N numbers the designer's input on the task, from 1, as everyone
	// names it: design 2. A request with no input has none.
	N int `json:"n,omitempty"`
	// Marked is input the designer made the current design at some point:
	// a design rather than advice. Once another is current it is
	// superseded, and stays on the record.
	Marked bool `json:"marked,omitempty"`
	// From is the seat that asked; Step is where the task goes back to,
	// TaskResearching or TaskWriting, in Round.
	From     string `json:"from"`
	Step     string `json:"step"`
	Round    int    `json:"round"`
	Question string `json:"question"`
	// For is the designer seat the researcher named; empty for any designer.
	For string `json:"for,omitempty"`
	// Designer is the seat that gave Input. A request past DesignLimit goes
	// to the owner instead, and has neither.
	Designer string `json:"designer,omitempty"`
	Input    string `json:"input,omitempty"`
	// Decision is the owner's decision the request was brought to: one past
	// the limit, or one the designer escalated because it needed more than
	// design input.
	Decision   string    `json:"decision,omitempty"`
	At         time.Time `json:"at"`
	AnsweredAt time.Time `json:"answered_at,omitzero"`
}

// DesignLimit bounds ordinary design input per step and round. Production
// requests may iterate without this limit; their groups retain production's
// validation and failure bounds.
const DesignLimit = 2

// Open reports a request still waiting for its answer.
func (r DesignRequest) Open() bool { return r.AnsweredAt.IsZero() }

// CurrentDesignInput is the task's current design, the target everyone
// works and judges to, if the designer has marked one.
func (t Task) CurrentDesignInput() (DesignRequest, bool) {
	for _, r := range t.Design {
		if t.CurrentDesign != "" && r.ID == t.CurrentDesign {
			return r, true
		}
	}
	return DesignRequest{}, false
}

// DesignNumbered is the designer's input numbered n.
func (t *Task) DesignNumbered(n int) *DesignRequest {
	for i := range t.Design {
		if r := &t.Design[i]; n > 0 && r.N == n {
			return r
		}
	}
	return nil
}

// nextDesignNumber numbers the next input the designer gives.
func (t Task) nextDesignNumber() int {
	n := 0
	for _, r := range t.Design {
		n = max(n, r.N)
	}
	return n + 1
}

// DesignAsk is a hand-off the loop asks for.
type DesignAsk struct {
	BriefVersion int
	// Requirements names only the reports covered by this production spec.
	Requirements []string
	Expected     *Task
	Reports      []Unreachable
	Assets       []WantedAsset
	From         string
	For          string
	Question     string
	// Owner is the decision the question becomes past DesignLimit.
	Owner DecisionInput
	// Also changes the task in the same change, such as keeping the
	// implementer's session.
	Also func(*Task)
}

// Designer is the seat that gives the task design input, if its team has
// one.
func (t Task) Designer() (Role, bool) {
	designers := t.RolesOf(RoleDesigner)
	if len(designers) == 0 {
		return Role{}, false
	}
	if r := t.OpenDesign(); r != nil {
		for _, seat := range designers {
			if seat.Name == r.For {
				return seat, true
			}
		}
	}
	return designers[0], true
}

// DesignsAt counts the hand-offs made from a step in the current round.
func (t Task) DesignsAt(step string) int {
	n := 0
	for _, r := range t.Design {
		if r.Step == step && r.Round == t.Round {
			n++
		}
	}
	return n
}

// OpenDesign is the request the task is with the designer for.
func (t *Task) OpenDesign() *DesignRequest {
	for i := len(t.Design) - 1; i >= 0; i-- {
		if r := &t.Design[i]; r.Open() && r.Decision == "" {
			return r
		}
	}
	return nil
}

// DesignDecision is the request a decision was opened for, if any.
func (t *Task) DesignDecision(decisionID string) *DesignRequest {
	for i := range t.Design {
		if r := &t.Design[i]; decisionID != "" && r.Decision == decisionID {
			return r
		}
	}
	return nil
}

// AskDesign hands a task to its designer from the step it is on, recording
// who asked and what, in one change. Past DesignLimit the question goes to
// the owner as a decision instead. A task no longer at a step that can ask,
// such as one stopped meanwhile, is left as it is.
func (s *Service) AskDesign(ctx context.Context, taskID string, ask DesignAsk, ends ...TurnEnd) (Task, error) {
	if ask.Assets != nil {
		if err := validateWanted(ask.Assets); err != nil {
			return Task{}, err
		}
	}
	if err := ask.Owner.validTaskDecision(); err != nil {
		return Task{}, err
	}
	return s.editTaskRecord(ctx, "", taskID, func(t *Task, v *Snapshot) error {
		if !assetBriefCurrent(v, *t, ask.BriefVersion) {
			return ErrConflict
		}
		if ask.Expected != nil && (!sameAssetRecord(*t, *ask.Expected) || t.Status != ask.Expected.Status) {
			return ErrConflict
		}
		designer, ok := t.Designer()
		if !ok {
			return errors.New("this task's team has no designer")
		}
		flow := TaskFlow(v, *t)
		if _, asks := flow.Asked(FlowOnCall, flow.stageFor(t.Status)); !asks {
			return fmt.Errorf("the task is no longer researching or being written: %w", ErrConflict)
		}
		if ask.Assets != nil && t.Status != TaskWriting {
			return errors.New("only the writing step can request production assets")
		}
		for _, seat := range t.RolesOf(RoleDesigner) {
			if seat.Name == ask.For {
				designer = seat
			}
		}
		t.Unreachable = MergeReports(t.Unreachable, ask.Reports)
		now := s.now().UTC()
		r := DesignRequest{ID: uid(), From: ask.From, For: ask.For, Step: t.Status, Round: t.Round, Question: text.Clip(ask.Question, 4000), At: now}
		if ask.Assets != nil {
			r.IntegrationPending = true
			r.Production = &Production{Assets: append([]WantedAsset(nil), ask.Assets...)}
			for _, c := range ask.Requirements {
				u := reportFor(t.Unreachable, c)
				if u == nil || obsoleteAssetReport(*t, project(v, t.ProjectID), *u) || u.AssetCreation == nil || !*u.AssetCreation {
					return fmt.Errorf("production must link an explicitly classified asset report: %s", c)
				}
				if !slices.Contains(r.Requirements, u.Criterion) {
					r.Requirements = append(r.Requirements, u.Criterion)
				}
				if !slices.ContainsFunc(r.AssetReports, func(old Unreachable) bool { return ReportKey(old) == ReportKey(*u) }) {
					r.AssetReports = append(r.AssetReports, *u)
				}
			}
			for _, report := range r.AssetReports {
				recordTask(v, now, t, "task.asset_routed", ask.From+": "+report.Criterion+": asset creation belongs to the designer; "+report.Why)
				t.Unreachable = slices.DeleteFunc(t.Unreachable, func(u Unreachable) bool { return ReportKey(u) == ReportKey(report) })
			}
			for i := range t.Unreachable {
				u := &t.Unreachable[i]
				if u.AssetCreation == nil && u.Routed == "" {
					u.Routed = "Classify the outstanding report after the partial production hand-off"
				}
			}
		}
		if ask.Also != nil {
			ask.Also(t)
		}
		if seat, ok := t.Role(ask.From); ok {
			for _, end := range ends {
				if end.HandOnWhy != "" {
					end.HandOnWhy = ""
					end.Problems = append(end.Problems, "hand-on ignored during a design question; ask again when this round finishes")
				}
				recordTurnEnd(v, t, stepKinds[r.Step], "", seat, end, now)
			}
		}
		t.Failures, t.RetryAt = 0, time.Time{}
		if r.Production == nil && t.DesignInputsAt(r.Step) >= DesignLimit {
			r.Decision = openTaskDecision(v, t, DecisionQuestion, ask.Owner, now).ID
		} else {
			t.Status, t.Detail = TaskDesigning, "With "+designer.Name+" for design input"
			recordTask(v, now, t, "task.designing", fmt.Sprintf("%s handed %s to %s for design input", ask.From, t.Objective, designer.Name))
		}
		t.Design = append(t.Design, r)
		t.UpdatedAt = now
		derive(v, t)
		return nil
	})
}

// DesignReply is what the designer answered a request with.
type DesignReply struct {
	Turn            int
	Delivered       []string
	Provenance      []DeliveredAsset
	Designer, Input string
	// Current is which design becomes the task's current one: CurrentThis
	// for this input, an earlier design's number to keep or restore it, or
	// 0 to leave it as it is, for input that is advice only. An escalation
	// changes nothing current: the owner decides first.
	Current int
	// Escalate brings the owner a decision instead of handing the task back.
	Escalate *DecisionInput
}

// CurrentThis marks the input being given as the current design.
const CurrentThis = -1

// RecordDesign keeps the designer's input on its request and hands the task
// back to the step that asked, in one change, so a restart never runs the
// designer twice or loses what it said. Input is numbered, and in the same
// change becomes the current design or restores an earlier one, as the
// designer said. A designer that escalates brings the owner a decision
// instead, and the task goes back once it is answered. A task stopped while
// the designer worked stays stopped.
func (s *Service) RecordDesign(ctx context.Context, taskID, requestID string, reply DesignReply) (Task, error) {
	if reply.Turn > 0 {
		return s.recordProduction(ctx, taskID, requestID, reply)
	}
	designer, escalate := reply.Designer, reply.Escalate
	if escalate != nil {
		if err := escalate.validTaskDecision(); err != nil {
			return Task{}, err
		}
	}
	return s.editTaskRecord(ctx, "", taskID, func(t *Task, v *Snapshot) error {
		r := t.OpenDesign()
		if t.Status != TaskDesigning || r == nil || r.ID != requestID {
			return fmt.Errorf("the task is no longer with the designer: %w", ErrConflict)
		}
		if r.Production != nil {
			return errors.New("production replies need a turn")
		}
		now := s.now().UTC()
		r.Designer, r.Input = designer, text.Clip(reply.Input, 6000)
		if r.Input != "" {
			r.N = t.nextDesignNumber()
		}
		t.Failures, t.RetryAt = 0, time.Time{}
		if escalate != nil {
			r.Decision = openTaskDecision(v, t, DecisionQuestion, *escalate, now).ID
		} else {
			if err := markCurrent(v, t, r, designer, reply.Current, now); err != nil {
				return err
			}
			r.AnsweredAt = now
			t.Status, t.Detail = r.Step, "Back from "+designer+" with design input"
			recordTask(v, now, t, "task.designed", fmt.Sprintf("%s gave design input on %s", designer, t.Objective))
		}
		t.UpdatedAt = now
		derive(v, t)
		return nil
	})
}

// markCurrent makes the design current names the task's current design:
// this request's input, or an earlier design by its number. Naming the one
// already current changes nothing.
func markCurrent(v *Snapshot, t *Task, this *DesignRequest, designer string, current int, now time.Time) error {
	if current == 0 {
		return nil
	}
	n := current
	if current == CurrentThis {
		if this.N == 0 {
			return errors.New("input with no words can't be the current design")
		}
		n = this.N
	}
	target := t.DesignNumbered(n)
	if target == nil {
		return fmt.Errorf("there is no design %d to make current", n)
	}
	target.Marked = true
	if t.CurrentDesign == target.ID {
		return nil
	}
	t.CurrentDesign = target.ID
	recordTask(v, now, t, "task.design_current", fmt.Sprintf("%s marked design %d current on %s", designer, target.N, t.Objective))
	return nil
}

// DesignInputsAt counts ordinary input only; finished asset iterations are unbounded.
func (t Task) DesignInputsAt(step string) int {
	n := 0
	for _, r := range t.Design {
		if r.Step == step && r.Round == t.Round && r.Production == nil {
			n++
		}
	}
	return n
}

// PendingAssetDesigns captures completed production visible to a draft turn.
func (t Task) PendingAssetDesigns() []string {
	var ids []string
	for _, r := range t.Design {
		if r.IntegrationPending && r.Production != nil && len(r.Production.Delivered) > 0 && !r.Open() {
			ids = append(ids, r.ID)
		}
	}
	return ids
}

// NeedsAssetIntegration holds delivered files for an implementer draft, never
// treating a classification correction as integration of assets or provenance.
func (t Task) NeedsAssetIntegration() bool {
	for _, r := range t.Design {
		if r.IntegrationPending && r.Production != nil && len(r.Production.Delivered) > 0 {
			return true
		}
	}
	return false
}
