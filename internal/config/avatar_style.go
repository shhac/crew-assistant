package config

import (
	"errors"
	"fmt"
	"maps"
	"slices"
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
	// by engine, under the engine's own name. Both hold only what the owner
	// changed: a colour left out is DefaultAvatarStyle's.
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

// DefaultAvatarStyle is the style with every default colour, which a
// config's own style is read over.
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
	if s.Background != "" && !slices.Contains(AvatarBackgrounds, s.Background) {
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
	usesRole := s.Background == "" || s.Background == BackgroundRoleModel || s.Background == BackgroundRole
	usesModel := s.Background == "" || s.Background == BackgroundRoleModel || s.Background == BackgroundModel
	defaults := DefaultAvatarStyle()
	var out []string
	if color := roleColor(role, s.RoleColors, defaults.RoleColors); usesRole && color != "" {
		out = append(out, color)
	}
	if color := modelColor(engine, model, s.ModelColors, defaults.ModelColors); usesModel && color != "" {
		out = append(out, color)
	}
	return out
}

// roleColor is a role's colour, in the owner's colours before the defaults.
func roleColor(role string, maps ...map[string]string) string {
	for _, colors := range maps {
		if color, ok := colors[role]; ok {
			return color
		}
	}
	return ""
}

// modelColor is a model's colour: that of the longest key found in its
// name, such as opus in claude-opus-5-5, or else its engine's. A key that
// is the engine's own name counts only as the engine's, so claude never
// outweighs a family named inside a Claude model's id. Each is looked for
// in the owner's colours before the defaults.
func modelColor(engine, model string, maps ...map[string]string) string {
	for _, colors := range maps {
		if key := longestKeyIn(strings.ToLower(model), engine, colors); key != "" {
			return colors[key]
		}
	}
	return roleColor(engine, maps...)
}

// longestKeyIn is the longest key of colors found in name, but for the key
// except; of two as long, the first in order, so the answer never changes
// between calls.
func longestKeyIn(name, except string, colors map[string]string) string {
	best := ""
	for _, key := range slices.Sorted(maps.Keys(colors)) {
		if key != except && len(key) > len(best) && strings.Contains(name, strings.ToLower(key)) {
			best = key
		}
	}
	return best
}
