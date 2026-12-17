package config

import (
	"errors"
	"fmt"
	"strings"
)

// AvatarStyle is what goes behind the faces Codex draws, so a member's role
// and model show at a glance. A look that names its own background wins
// over it.
type AvatarStyle struct {
	// Background is which colours go behind a face: BackgroundRoleModel
	// splits it diagonally between the two; empty is that default.
	Background string `json:"background"`
	// RoleColors are by role, with "assistant" for an assistant. ModelColors
	// are by any part of a model's name, the longest match winning, or else
	// by engine. A colour left out falls back to the default.
	RoleColors  map[string]string `json:"role_colors"`
	ModelColors map[string]string `json:"model_colors"`
}

const (
	BackgroundRoleModel = "role+model"
	BackgroundRole      = "role"
	BackgroundModel     = "model"
	BackgroundPlain     = "plain"
)

// AvatarBackgrounds are the choices of Background.
var AvatarBackgrounds = []string{BackgroundRoleModel, BackgroundRole, BackgroundModel, BackgroundPlain}

// AssistantRole is the key of an assistant's colour in RoleColors.
const AssistantRole = "assistant"

func DefaultAvatarStyle() AvatarStyle {
	return AvatarStyle{
		Background: BackgroundRoleModel,
		RoleColors: map[string]string{
			"implementer": "#F4A261", "reviewer": "#2A9D8F", "qa": "#E9C46A", "researcher": "#8AB6D6",
			"designer": "#E5989B", "pm": "#B8A1E3", AssistantRole: "#A8C5A8",
		},
		ModelColors: map[string]string{
			"fable": "#B5543A", "opus": "#D97757", "sonnet": "#E8B98A", "haiku": "#F2D9B8", "claude": "#D97757",
			"gpt": "#74AA9C", "codex": "#74AA9C", "openai-compatible": "#9AA5B1",
		},
	}
}

func (s AvatarStyle) validate() error {
	switch s.Background {
	case "", BackgroundRoleModel, BackgroundRole, BackgroundModel, BackgroundPlain:
	default:
		return fmt.Errorf("avatars.background must be one of %s", strings.Join(AvatarBackgrounds, ", "))
	}
	for name, colors := range map[string]map[string]string{"role_colors": s.RoleColors, "model_colors": s.ModelColors} {
		for key, color := range colors {
			if key == "" || len(key) > 80 || !hexColor.MatchString(color) {
				return errors.New("avatars." + name + " must map short names to #RRGGBB colors")
			}
		}
	}
	return nil
}

// Colors are what goes behind the face of someone in role on a model: none
// for a plain background, or else the role's and the model's, whichever the
// style uses and has a colour for.
func (s AvatarStyle) Colors(role, engine, model string) []string {
	var out []string
	add := func(color string) {
		if color != "" {
			out = append(out, color)
		}
	}
	defaults := DefaultAvatarStyle()
	if s.Background != BackgroundModel && s.Background != BackgroundPlain {
		add(colorFor(role, "", s.RoleColors, defaults.RoleColors))
	}
	if s.Background != BackgroundRole && s.Background != BackgroundPlain {
		add(colorFor(model, engine, s.ModelColors, defaults.ModelColors))
	}
	return out
}

// colorFor is the colour of the longest key found in name, or else of the
// key that is exactly fallback, in the owner's colours before the defaults.
func colorFor(name, fallback string, maps ...map[string]string) string {
	name = strings.ToLower(name)
	for _, colors := range maps {
		best := ""
		for key := range colors {
			if name != "" && len(key) > len(best) && strings.Contains(name, strings.ToLower(key)) {
				best = key
			}
		}
		if best != "" {
			return colors[best]
		}
		if color, ok := colors[fallback]; ok && fallback != "" {
			return color
		}
	}
	return ""
}
