package config

import (
	"slices"
	"testing"
)

func TestAvatarColoursFollowRoleAndModel(t *testing.T) {
	d := DefaultAvatarStyle()
	for name, c := range map[string]struct {
		style               AvatarStyle
		role, engine, model string
		want                []string
	}{
		"role and model":       {d, "reviewer", "claude", "claude-opus-5-5", []string{d.RoleColors["reviewer"], d.ModelColors["opus"]}},
		"engine when no model": {d, "qa", "codex", "", []string{d.RoleColors["qa"], d.ModelColors["codex"]}},
		"an unset style":       {AvatarStyle{}, "pm", "claude", "sonnet", []string{d.RoleColors["pm"], d.ModelColors["sonnet"]}},
		"role only":            {AvatarStyle{Background: BackgroundRole}, "pm", "claude", "sonnet", []string{d.RoleColors["pm"]}},
		"model only":           {AvatarStyle{Background: BackgroundModel}, "pm", "claude", "sonnet", []string{d.ModelColors["sonnet"]}},
		"plain":                {AvatarStyle{Background: BackgroundPlain}, "pm", "claude", "sonnet", nil},
		"the owner's colours":  {AvatarStyle{RoleColors: map[string]string{"pm": "#000001"}, ModelColors: map[string]string{"opus-5-5": "#000002", "opus": "#000003"}}, "pm", "claude", "claude-opus-5-5", []string{"#000001", "#000002"}},
		"an unknown role":      {d, "juggler", "mystery", "unheard-of", nil},
	} {
		if got := c.style.Colors(c.role, c.engine, c.model); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}
}

func TestAvatarStyleIsValidated(t *testing.T) {
	c := Default()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.Avatars.Background = "stripes"
	if c.Validate() == nil {
		t.Fatal("an unknown background was accepted")
	}
	c = Default()
	c.Avatars.ModelColors["opus"] = "orange"
	if c.Validate() == nil {
		t.Fatal("a colour that isn't #RRGGBB was accepted")
	}
}
