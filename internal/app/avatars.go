package app

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/shhac/crew-assistant/internal/avatars"
	"github.com/shhac/crew-assistant/internal/config"
	"github.com/shhac/crew-assistant/internal/core"
	"github.com/shhac/crew-assistant/internal/roles"
	"github.com/shhac/crew-assistant/internal/text"
)

var kindWords = map[string]string{
	core.RoleResearcher:  "the researcher, who works out what each task needs",
	core.RoleDesigner:    "the designer, who gives design input when asked",
	core.RoleImplementer: "the implementer, who writes the work",
	core.RoleReviewer:    "a reviewer, who checks the work carefully",
	core.RoleQA:          "QA, who runs the checks",
	core.RolePM:          "the PM, who keeps the to-do list in order",
}

// roleWords says what a member does, in the roles it holds.
func roleWords(kinds []string) string {
	var words []string
	for _, kind := range kinds {
		words = append(words, kindWords[kind])
	}
	return strings.Join(words, " and ")
}

// codexPainter draws with Codex, as the config says at the time of drawing.
// Its session has a Codex home of its own, so a drawing never shares a
// runtime with the team's turns.
type codexPainter struct{ a *App }

func (p codexPainter) Paint(ctx context.Context, character string) ([]byte, error) {
	binary, home := p.a.Config().Engines.Binary("codex")
	state := p.a.Core.StateDirectory()
	return avatars.CodexPainter{Runner: roles.Native{}, Spec: roles.Spec{
		Binary: binary, Home: home,
		RuntimeHome: filepath.Join(state, "roles", "painter"),
		WorkDir:     filepath.Join(state, "roles", "painter-work"),
	}}.Paint(ctx, character)
}

// Ready holds a drawing to the owner's usage limit on Codex, as a team's
// turn is held.
func (p codexPainter) Ready(ctx context.Context) error {
	if wait, detail := p.a.Work.UsageWait(ctx, "codex"); !wait.IsZero() {
		return errors.New(detail)
	}
	return nil
}

// startDrawing draws a character in the background, one picture at a time,
// and hands the stored picture to done. A drawing takes minutes, so the
// dashboard shows it as under way and then the picture or what went wrong.
func (a *App) startDrawing(ctx context.Context, key, character string, done func(context.Context, string) error) error {
	if a.Painter == nil {
		return errors.New("drawing needs Codex, which demo mode doesn't use")
	}
	if gate, ok := a.Painter.(avatars.Gate); ok {
		if err := gate.Ready(ctx); err != nil {
			return err
		}
	}
	if err := a.markDrawing(key); err != nil {
		return err
	}
	go func() {
		defer a.drawings.Done()
		ctx, cancel := context.WithTimeout(a.lifetime(), 12*time.Minute)
		defer cancel()
		a.paint.Lock()
		defer a.paint.Unlock()
		a.setDrawing(key, finished(a.draw(ctx, character, done)))
	}()
	return nil
}

// draw paints a character, stores the picture and hands it to done.
func (a *App) draw(ctx context.Context, character string, done func(context.Context, string) error) error {
	data, err := a.Painter.Paint(ctx, character)
	if err != nil {
		return err
	}
	image, err := a.Avatars().Put(data)
	if err != nil {
		return err
	}
	return done(ctx, image)
}

// drawSoon starts a drawing that is a side effect of something else, such
// as adding a member; when it cannot start, that is shown as its status. A
// conflict means one is already under way, whose status stands.
func (a *App) drawSoon(key string, start func() error) {
	err := start()
	if err == nil || errors.Is(err, core.ErrConflict) {
		return
	}
	a.setDrawing(key, finished(err))
}

// drawingKey keys an assistant profile's picture in the drawing status,
// apart from the members' ids.
func drawingKey(profile string) string { return "assistant:" + profile }

type drawing struct {
	busy    bool
	failure string
}

func finished(err error) drawing {
	if err == nil {
		return drawing{}
	}
	return drawing{failure: "Couldn't draw it: " + err.Error()}
}

func (a *App) drawingOf(key string) drawing {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.drawing[key]
}

// markDrawing claims a picture for one drawing; checking and claiming under
// one lock means two requests never both start one.
func (a *App) markDrawing(key string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.drawingsClosed || a.stop.Stopping() {
		return errStoppingRefused
	}
	if a.drawing[key].busy {
		return fmt.Errorf("already drawing: %w", core.ErrConflict)
	}
	a.drawing[key] = drawing{busy: true}
	a.drawings.Add(1)
	return nil
}

func (a *App) setDrawing(key string, d drawing) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.drawing[key] = d
}

// DrawMember draws a team member's face, from look if given, or else from
// how it was last described; with neither, from a look designed for them,
// unlike their teammates', which is kept as theirs to edit.
func (a *App) DrawMember(ctx context.Context, id, look string) error {
	snap, err := a.Core.Snapshot(ctx)
	if err != nil {
		return err
	}
	m, ok := snap.Member(id)
	if !ok {
		return core.ErrNotFound
	}
	look, err = resolveLook(look, m.Avatar.Look)
	if err != nil {
		return err
	}
	if look == "" {
		look = avatars.ChooseLook(m.ID, a.looksBut(snap, m.ID))
	}
	// How a member works is left out: it says nothing of a face, and reads
	// as a cue for the stock picture of someone in software.
	character := m.Name + ", " + roleWords(m.Kinds) + "."
	if m.Personality != "" {
		character += " Personality: " + text.Clip(m.Personality, 200)
	}
	if m.Description != "" {
		character += " Who they are: " + text.Clip(m.Description, core.MaxMemberDescription)
	}
	role := ""
	if len(m.Kinds) > 0 {
		role = m.Kinds[0]
	}
	character += described(look, a.Config().Avatars.Colors(role, m.Engine, m.Model))
	return a.startDrawing(ctx, m.ID, character, func(ctx context.Context, image string) error {
		return a.Core.SetMemberPicture(ctx, m.ID, image, look)
	})
}

// DrawAssistant draws an assistant profile's face and puts it in the
// config, from look if given, or else from how it was last described.
func (a *App) DrawAssistant(ctx context.Context, id, look string) error {
	p, ok := a.Config().Profile(id)
	if !ok {
		return core.ErrNotFound
	}
	look, err := resolveLook(look, p.Avatar.Look)
	if err != nil {
		return err
	}
	if look == "" {
		snap, err := a.Core.Snapshot(ctx)
		if err != nil {
			return err
		}
		look = avatars.ChooseLook(drawingKey(id), a.looksBut(snap, id))
	}
	character := p.Name + ", a calm personal assistant who runs projects for its owner. Personality: " + text.Clip(p.Personality, 200) +
		described(look, a.Config().Avatars.Colors(config.AssistantRole, p.Model.Engine, p.Model.Model))
	return a.startDrawing(ctx, drawingKey(id), character, func(_ context.Context, image string) error {
		return a.editAssistants(func(next *config.Config) error {
			drawn := next.ProfileRef(id)
			if drawn == nil {
				return errors.New("the assistant was deleted while it was being drawn")
			}
			drawn.Avatar.Image, drawn.Avatar.Look = image, look
			return nil
		})
	})
}

// resolveLook is the look to draw from: the one given, or else the last.
func resolveLook(given, last string) (string, error) {
	look := strings.TrimSpace(given)
	if look == "" {
		look = last
	}
	if len(look) > config.MaxLook {
		return "", fmt.Errorf("a look is at most %d characters", config.MaxLook)
	}
	return look, nil
}

// described ends a character with what is behind the face and its look.
func described(look string, colors []string) string {
	out := ""
	if backdrop := avatars.Backdrop(colors); backdrop != "" {
		out = " " + backdrop
	}
	return out + " Their look: " + look
}

// looksBut are the looks of every member and assistant but the one id
// names, which a look designed for it should be unlike.
func (a *App) looksBut(snap core.Snapshot, id string) []string {
	var looks []string
	for _, m := range snap.Members {
		if m.ID != id && m.Avatar.Look != "" {
			looks = append(looks, m.Avatar.Look)
		}
	}
	for _, p := range a.Config().Assistants {
		if p.ID != id && p.Avatar.Look != "" {
			looks = append(looks, p.Avatar.Look)
		}
	}
	return looks
}

// WaitForDrawings returns once every drawing under way has finished.
func (a *App) WaitForDrawings() { a.drawings.Wait() }

// closeDrawings refuses new drawings and waits for those under way, as the
// daemon stops. Refusing first keeps a new one from starting as it waits.
func (a *App) closeDrawings() {
	a.mu.Lock()
	a.drawingsClosed = true
	a.mu.Unlock()
	a.drawings.Wait()
}
