package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAvatarColoursFollowRoleAndModel(t *testing.T) {
	d := DefaultAvatarStyle()
	for name, c := range map[string]struct {
		style               AvatarStyle
		role, engine, model string
		want                []string
	}{
		"role and model":                       {d, "reviewer", "claude", "claude-opus-5-5", []string{d.RoleColors["reviewer"], d.ModelColors["opus"]}},
		"engine when no model":                 {d, "qa", "codex", "", []string{d.RoleColors["qa"], d.ModelColors["codex"]}},
		"an unset style":                       {AvatarStyle{}, "pm", "claude", "sonnet", []string{d.RoleColors["pm"], d.ModelColors["sonnet"]}},
		"role only":                            {AvatarStyle{Background: BackgroundRole}, "pm", "claude", "sonnet", []string{d.RoleColors["pm"]}},
		"model only":                           {AvatarStyle{Background: BackgroundModel}, "pm", "claude", "sonnet", []string{d.ModelColors["sonnet"]}},
		"plain":                                {AvatarStyle{Background: BackgroundPlain}, "pm", "claude", "sonnet", nil},
		"the owner's colours":                  {AvatarStyle{RoleColors: map[string]string{"pm": "#000001"}, ModelColors: map[string]string{"opus-5-5": "#000002", "opus": "#000003"}}, "pm", "claude", "claude-opus-5-5", []string{"#000001", "#000002"}},
		"a family inside a full id":            {d, "qa", "claude", "claude-haiku-4-5", []string{d.RoleColors["qa"], d.ModelColors["haiku"]}},
		"a family as long as the engine":       {d, "qa", "claude", "claude-sonnet-5", []string{d.RoleColors["qa"], d.ModelColors["sonnet"]}},
		"the newest family":                    {d, "qa", "claude", "claude-fable-5-2", []string{d.RoleColors["qa"], d.ModelColors["fable"]}},
		"an unknown model on a known engine":   {d, "qa", "codex", "mystery-9", []string{d.RoleColors["qa"], d.ModelColors["codex"]}},
		"the owner's engine colour":            {AvatarStyle{ModelColors: map[string]string{"claude": "#000004"}}, "qa", "claude", "claude-opus-5-5", []string{d.RoleColors["qa"], d.ModelColors["opus"]}},
		"the owner's engine colour, no family": {AvatarStyle{ModelColors: map[string]string{"claude": "#000004"}}, "qa", "claude", "", []string{d.RoleColors["qa"], "#000004"}},
		"keys of one length":                   {AvatarStyle{ModelColors: map[string]string{"opus": "#000005", "five": "#000006"}}, "qa", "claude", "opus-five", []string{d.RoleColors["qa"], "#000006"}},
		"a key in capitals":                    {AvatarStyle{ModelColors: map[string]string{"Opus": "#000007"}}, "qa", "claude", "claude-opus-5-5", []string{d.RoleColors["qa"], "#000007"}},
		"an unknown role":                      {d, "juggler", "mystery", "unheard-of", nil},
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
	for name, change := range map[string]func(*AvatarStyle){
		"a colour that isn't #RRGGBB": func(s *AvatarStyle) { s.ModelColors["opus"] = "orange" },
		"a role colour that isn't":    func(s *AvatarStyle) { s.RoleColors["pm"] = "#12345" },
		"an empty name":               func(s *AvatarStyle) { s.RoleColors[""] = "#123456" },
		"a name too long":             func(s *AvatarStyle) { s.ModelColors[strings.Repeat("x", 81)] = "#123456" },
	} {
		c = Default()
		c.Avatars.RoleColors, c.Avatars.ModelColors = map[string]string{}, map[string]string{}
		change(&c.Avatars)
		if c.Validate() == nil {
			t.Fatalf("%s was accepted", name)
		}
	}
}

// A config file holds only the colours its owner changed, so a default
// never outweighs one of theirs and later defaults still reach them.
func TestALoadedConfigKeepsOnlyTheOwnersColours(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"avatars": {"model_colors": {"gpt": "#000001"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Avatars.ModelColors) != 1 || len(c.Avatars.RoleColors) != 0 {
		t.Fatalf("the defaults were read into the owner's colours: %+v", c.Avatars)
	}
	d := DefaultAvatarStyle()
	if got := c.Avatars.Colors("qa", "codex", "gpt-5-codex"); !slices.Equal(got, []string{d.RoleColors["qa"], "#000001"}) {
		t.Fatalf("the owner's colour should win over a default: %v", got)
	}
}
