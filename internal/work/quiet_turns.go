package work

import (
	"context"

	"github.com/shhac/crew-assistant/internal/core"
)

// watchQuietTurns tells the owner of each turn that is still running but has
// reported nothing for longer than core.QuietNotice, and stops the turns the
// owner said to stop. A stopped turn ends as any interrupted one does.
func (lp *Loop) watchQuietTurns(ctx context.Context, snap core.Snapshot) error {
	var quiet []core.Turn
	for _, turn := range lp.Turns() {
		if lp.now().Sub(turn.LastActivityAt) > core.QuietNotice {
			quiet = append(quiet, turn)
		}
	}
	for _, d := range snap.Decisions {
		if d.Kind == core.DecisionQuietTurn && d.Status == core.DecisionResolved && d.Disposition == core.DispositionChoice && d.Answer == core.ChoiceStopTurn {
			lp.jobs.cancelClaim(d.Claim)
		}
	}
	if !snap.QuietTurnsToNotice(quiet) {
		return nil
	}
	return lp.Core.NoticeQuietTurns(ctx, quiet)
}
