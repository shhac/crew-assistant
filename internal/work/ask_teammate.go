package work

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shhac/crew-assistant/internal/core"
	"github.com/shhac/crew-assistant/internal/roles"
	"github.com/shhac/crew-assistant/internal/text"
)

const (
	// maxAsks is how many questions a turn may put to its teammates.
	maxAsks = 3
	// askWait bounds a teammate's answer, which the asking turn waits for.
	askWait = 5 * time.Minute
	// askedMidTurn marks the prompt of a teammate answering one.
	askedMidTurn = "is in the middle of their turn on this task and asks you"
)

// teammateAsks is a turn that may put questions to its teammates: how many
// it has asked, and what a teammate answering reads the asker's files with.
type teammateAsks struct {
	count     int
	read, env []string
}

// asking lets a task's role put questions to its teammates while it works:
// each answers in a turn of its own, reading the asker's files as they
// stand, while the asker waits.
func (r roleTools) asking(read, env []string) roleTools {
	r.ask = &teammateAsks{read: read, env: env}
	return r
}

// askTeammate puts question to the teammate to names, by seat or role, and
// gives back what they said. The teammate changes nothing by answering and
// can't ask anyone in turn.
func (r roleTools) askTeammate(ctx context.Context, to, question string) (string, error) {
	if r.ask.count >= maxAsks {
		return "", fmt.Errorf("you can ask your teammates at most %d questions a turn; go on with what you have", maxAsks)
	}
	_, token, _ := core.FenceOf(ctx)
	t, seat, err := r.lp.Core.AskTeammateNow(ctx, r.projectID, r.taskID, token, r.name, to, question)
	if err != nil {
		return "", hideProjects(err)
	}
	r.ask.count++
	answer, err := r.teammateAnswer(ctx, t, seat, question)
	if recordErr := r.keepAnswer(t.ID, token, seat, question, answer, err); recordErr != nil {
		return "", recordErr
	}
	if err != nil {
		return "", fmt.Errorf("%s could not answer (%v); go on without them", seat.Name, err)
	}
	return fmt.Sprintf("%s answered:\n\n%s", seat.Name, answer), nil
}

// keepAnswer frees the teammate and keeps the exchange, even when the asking
// turn was stopped while it waited.
func (r roleTools) keepAnswer(taskID, token string, seat core.Role, question, answer string, failed error) error {
	failure := ""
	if failed != nil {
		failure = failed.Error()
	}
	return r.lp.Core.TeammateAnswered(context.Background(), taskID, token, r.name, seat, question, answer, failure)
}

// teammateAnswer runs the teammate's turn: in the asker's slot when both
// use one engine, since the asker only waits meanwhile, and otherwise in a
// free slot of the teammate's engine, never waiting for one.
func (r roleTools) teammateAnswer(ctx context.Context, t core.Task, seat core.Role, question string) (string, error) {
	if wait, detail := r.lp.usageWait(ctx, seat); !wait.IsZero() {
		return "", errors.New(detail)
	}
	if seat.Engine != r.engine {
		if !r.lp.admit(seat.Engine) {
			return "", fmt.Errorf("%s has no free turn right now", seat.Name)
		}
		defer r.lp.free(seat.Engine)
	}
	turn, cancel := context.WithTimeout(ctx, askWait)
	defer cancel()
	// The answer is part of a turn already under way, so it does not wait
	// for the owner to go quiet.
	turn = context.WithValue(context.WithValue(turn, slotKey{}, seat.Engine), ownerAskedKey{}, true)
	result, err := r.lp.runRole(turn, r.teammateSpec(t, seat, question))
	if err != nil {
		return "", err
	}
	answer := text.Clip(strings.TrimSpace(result.Text), 4000)
	if answer == "" {
		return "", errors.New("they gave no answer")
	}
	return answer, nil
}

// teammateSpec is the teammate's turn: read-only over the asker's files,
// with tools that look tasks up and change nothing.
func (r roleTools) teammateSpec(t core.Task, seat core.Role, question string) roles.Spec {
	kind := seat.Answering()
	spec := r.lp.baseSpec(seat, r.workDir, r.teammatePrompt(t, seat, question))
	spec.Read, spec.Env = r.ask.read, r.ask.env
	spec.ProjectID, spec.TaskID, spec.Role = t.ProjectID, t.ID, kind
	spec.Observer = r.lp.watchTurn(t, kind, seat, r.workDir, false)
	r.lp.withTools(&spec, roleTools{lp: r.lp, projectID: t.ProjectID, name: seat.Name, kind: kind})
	return spec
}

func (r roleTools) teammatePrompt(t core.Task, seat core.Role, question string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are %s, on the team working on the task “%s”.\n", seat.Name, t.Objective)
	if len(t.Criteria) > 0 {
		b.WriteString("\nIts requirements:\n")
		for _, c := range t.Criteria {
			fmt.Fprintf(&b, "- %s\n", c)
		}
	}
	fmt.Fprintf(&b, "\n%s, the %s, %s:\n\n%s\n\n", r.name, r.kind, askedMidTurn, question)
	b.WriteString("The current directory is their working copy as it stands right now, unfinished; read what you need from it. Do not modify anything. Answer them directly in a few plain sentences, and say so plainly if you can't tell. They are waiting for your answer, so be quick. This is not a review: you give no verdict, and you change nothing by answering.")
	return b.String()
}
