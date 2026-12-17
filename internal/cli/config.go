package cli

import (
	"fmt"
	"strconv"
	"strings"

	libcli "github.com/shhac/lib-agent-cli/cli"
	output "github.com/shhac/lib-agent-output"
	"github.com/spf13/cobra"

	"github.com/shhac/crew-assistant/internal/config"
)

// configCommand is `config get/set/unset/list`. Which file they work on is
// only known once --config is parsed, after the commands exist, so each verb
// runs on a command built for it then.
func configCommand(o *options) *cobra.Command {
	build := func() *cobra.Command {
		return libcli.ConfigCommand(o.globals, configKeys(o), libcli.WithDocument(config.Document(o.configPath), config.Config{}))
	}
	cmd := build()
	for _, verb := range cmd.Commands() {
		verb.RunE = func(c *cobra.Command, args []string) error {
			if (verb.Name() == "set" || verb.Name() == "unset") && len(args) > 0 && (args[0] == "autopilot" || strings.HasPrefix(args[0], "autopilot.")) {
				key := args[0]
				if verb.Name() == "unset" && key == "autopilot.modes" {
					for _, setting := range autopilotConfigKeys(o) {
						if !strings.HasPrefix(setting.Name, "autopilot.modes.") {
							continue
						}
						if err := setting.Unset(); err != nil {
							return err
						}
					}
					return libcli.EmitItem(c.OutOrStdout(), o.globals.Format, map[string]bool{"reset": true})
				}
				known := false
				for _, setting := range autopilotConfigKeys(o) {
					if setting.Name == key {
						known = true
						break
					}
				}
				if !known {
					return fmt.Errorf("%s is protected; change individual autopilot modes instead", key)
				}
			}
			built, _, err := build().Find([]string{verb.Name()})
			if err != nil {
				return err
			}
			return built.RunE(c, args)
		}
	}
	cmd.AddCommand(&cobra.Command{Use: "path", Short: "Show where the config file is", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error { return o.emit(map[string]string{"path": o.configPath}) }})
	cmd.AddCommand(&cobra.Command{Use: "show", Short: "Show the whole config", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(o.configPath)
		if err != nil {
			return err
		}
		return o.emit(cfg)
	}})
	cmd.AddCommand(&cobra.Command{Use: "validate", Short: "Check the config file", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		if _, err := config.Load(o.configPath); err != nil {
			return err
		}
		return o.emit(map[string]bool{"valid": true})
	}})
	return cmd
}

// configProblems are the keys in the config file that have no effect, said
// where the owner will see them.
func configProblems(path string) []string {
	var problems []string
	for _, k := range config.UnknownKeys(path) {
		problems = append(problems, k.String())
	}
	return problems
}

// configKeys are the settings `config get/set/unset` reach, each named by its
// path in the file. A change is checked against the whole config before it is
// saved, and goes through the daemon when one is running.
func configKeys(o *options) []libcli.ConfigKey {
	doc := config.Document(o.configPath)
	b := libcli.ConfigBinding[config.Config]{
		Read: func() (config.Config, error) { return config.Load(o.configPath) },
		Update: func(change func(*config.Config) error) error {
			c, err := config.Load(o.configPath)
			if err != nil {
				return err
			}
			if err := change(&c); err != nil {
				return err
			}
			if err := c.Validate(); err != nil {
				return output.Wrap(err, output.FixableByAgent)
			}
			return o.saveConfig(c)
		},
		Default: config.Default,
		Doc:     &doc,
	}
	keys := []libcli.ConfigKey{
		withValues(libcli.StringKey(b, "upgrade.mode", "Updates: off, ask or automatic (wait for a quiet moment, at most 6h)", func(c *config.Config) *string { return &c.Upgrade.Mode }, nil), "off", "ask", "automatic"),
		libcli.StringKey(b, "upgrade.check_interval", "How often releases are checked; at least 15m", func(c *config.Config) *string { return &c.Upgrade.CheckInterval }, nil),
		libcli.StringKey(b, "upgrade.source_repo", "The release repository, owner/name", func(c *config.Config) *string { return &c.Upgrade.SourceRepo }, nil),
		libcli.StringKey(b, "upgrade.formula", "The Homebrew formula, owner/tap/formula", func(c *config.Config) *string { return &c.Upgrade.Formula }, nil),
		libcli.StringKey(b, "upgrade.release_api_url", "Release API URL override; empty follows source_repo", func(c *config.Config) *string { return &c.Upgrade.ReleaseAPIURL }, nil),
		libcli.StringKey(b, "upgrade.formula_url", "Formula URL override; empty follows formula", func(c *config.Config) *string { return &c.Upgrade.FormulaURL }, nil),
		libcli.StringKey(b, "assistant.seat", "The id of the assistant in the seat, from assistants; empty is no one", func(c *config.Config) *string { return &c.Assistant.Seat }, nil),
		libcli.JSONKey[config.Config, []config.AssistantProfile](b, "assistants", "The assistant profiles, each with its name, personality, avatar and model, as a JSON array", func(c *config.Config) *[]config.AssistantProfile { return &c.Assistants }, nil),
		libcli.OneOfKey(b, "models.suggestions.engine", "The engine that suggests next messages and writes loading lines; empty is the approved small models", func(c *config.Config) *string { return &c.Models.Suggestions.Engine }, append([]string{""}, config.EnginesFor(config.UseSmall)...)),
		libcli.StringKey(b, "models.suggestions.provider", "The id of the API provider its model runs on, from engines.providers; empty is engines.openai-compatible", func(c *config.Config) *string { return &c.Models.Suggestions.Provider }, nil),
		libcli.StringKey(b, "models.suggestions.model", "The model that suggests next messages and writes loading lines", func(c *config.Config) *string { return &c.Models.Suggestions.Model }, nil),
		libcli.OneOfKey(b, "models.suggestions.effort", "Its reasoning effort; empty is the model's default", func(c *config.Config) *string { return &c.Models.Suggestions.Effort }, config.Efforts),
		libcli.StringKey(b, "engines.openai-compatible.base_url", "The OpenAI-compatible endpoint", func(c *config.Config) *string { return &c.Engines.OpenAICompatible.BaseURL }, nil),
		libcli.EnvNameKey(b, "engines.openai-compatible.api_key_env", "The environment variable holding the endpoint's key; empty sends none, which only an endpoint on this machine accepts", func(c *config.Config) *string { return &c.Engines.OpenAICompatible.APIKeyEnv }),
		libcli.OneOfKey(b, "engines.openai-compatible.effort_parameter", "Where the endpoint reads a reasoning effort: reasoning_effort (OpenAI, xAI) or reasoning.effort (gateways such as OpenRouter); empty is reasoning_effort", func(c *config.Config) *string { return &c.Engines.OpenAICompatible.EffortParameter }, []string{"", "reasoning_effort", "reasoning.effort"}),
		libcli.JSONKey[config.Config, []config.Provider](b, "engines.providers", "Further OpenAI-compatible endpoints, each with an id, name, base_url, api_key_env and effort_parameter, as a JSON array", func(c *config.Config) *[]config.Provider { return &c.Engines.Providers }, nil),
		libcli.IntKey(b, "limits.max_model_calls_per_day", "The most assistant model calls a day", func(c *config.Config) *int { return &c.Limits.MaxModelCallsPerDay }, 1, 100000),
		libcli.IntKey(b, "limits.max_model_turns", "The most tool turns in one assistant reply", func(c *config.Config) *int { return &c.Limits.MaxModelTurns }, 1, 32),
		boolKey(b, "chat.loading_phrases.enabled", "Show small-model captions while the assistant thinks", func(c *config.Config) *bool { return &c.Chat.LoadingPhrases.Enabled }),
		libcli.OneOfKey(b, "avatars.background", "What goes behind a drawn face: colours for the role and the model, one of them, or a plain background", func(c *config.Config) *string { return &c.Avatars.Background }, config.AvatarBackgrounds),
		libcli.JSONKey[config.Config, map[string]string](b, "avatars.role_colors", "The colour behind a drawn face for each role, and for assistant, as a JSON object of #RRGGBB colours; a role left out keeps its default", func(c *config.Config) *map[string]string { return &c.Avatars.RoleColors }, nil),
		libcli.JSONKey[config.Config, map[string]string](b, "avatars.model_colors", "The colour behind a drawn face for each model, by any part of its name or by engine, as a JSON object of #RRGGBB colours; the longest match wins", func(c *config.Config) *map[string]string { return &c.Avatars.ModelColors }, nil),
		libcli.OneOfKey(b, "assistant.theme", "The dashboard's appearance", func(c *config.Config) *string { return &c.Assistant.Theme }, []string{config.ThemeSystem, config.ThemeLight, config.ThemeDark}),
		libcli.StringKey(b, "dashboard.addr", "The loopback address the dashboard listens on", func(c *config.Config) *string { return &c.Dashboard.Addr }, nil),
		libcli.OneOfKey(b, "dashboard.tailscale", "Share the dashboard on the tailnet with Tailscale Serve", func(c *config.Config) *string { return &c.Dashboard.Tailscale }, []string{"off", "serve"}),
		withValues(libcli.IntKey(b, "dashboard.tailscale_port", "The port Tailscale Serve uses", func(c *config.Config) *int { return &c.Dashboard.TailscalePort }, 1, 65535), "443", "8443", "10000"),
		libcli.JSONKey[config.Config, []string](b, "dashboard.allowed_users", "The tailnet logins allowed in, as a JSON array", func(c *config.Config) *[]string { return &c.Dashboard.AllowedUsers }, nil),
		libcli.EnvNameKey(b, "slack.bot_token_env", "The environment variable holding the Slack bot token", func(c *config.Config) *string { return &c.Slack.BotTokenEnv }),
		libcli.EnvNameKey(b, "slack.app_token_env", "The environment variable holding the Slack app token", func(c *config.Config) *string { return &c.Slack.AppTokenEnv }),
		libcli.StringKey(b, "slack.owner_user_id", "The owner's Slack user ID", func(c *config.Config) *string { return &c.Slack.OwnerUserID }, nil),
		libcli.StringKey(b, "slack.workspace_id", "The Slack workspace ID the bot connects to", func(c *config.Config) *string { return &c.Slack.WorkspaceID }, nil),
		libcli.StringKey(b, "slack.project_id", "The project whose PM answers Slack messages; empty uses the assistant", func(c *config.Config) *string { return &c.Slack.ProjectID }, nil),
		boolKey(b, "linear.import_assignments", "Import Linear issues assigned to the owner", func(c *config.Config) *bool { return &c.Linear.ImportAssignments }),
		libcli.EnvNameKey(b, "linear.api_key_env", "The environment variable holding the Linear API key", func(c *config.Config) *string { return &c.Linear.APIKeyEnv }),
		libcli.JSONKey[config.Config, []string](b, "linear.team_ids", "The Linear teams to import from, as a JSON array", func(c *config.Config) *[]string { return &c.Linear.TeamIDs }, nil),
		libcli.JSONKey[config.Config, []config.Connection](b, "connections", "The agent CLIs the assistant may query, as a JSON array", func(c *config.Config) *[]config.Connection { return &c.Connections }, nil),
	}
	for _, name := range config.CLIEngineNames {
		engine := func(c *config.Config) *config.CLIEngine { return c.Engines.CLIRef(name) }
		prefix := "engines." + name + "."
		keys = append(keys,
			libcli.StringKey(b, prefix+"bin", "The "+name+" executable; empty is "+name+" on PATH", func(c *config.Config) *string { return &engine(c).Bin }, nil),
			libcli.PathKey(b, prefix+"home", "The "+name+" login home; empty is the default", func(c *config.Config) *string { return &engine(c).Home }),
		)
		if name == "codex" {
			keys = append(keys, libcli.PathKey(b, prefix+"browser_bridge_home", "The ChatGPT browser bridge home; empty uses the owner's ~/.codex without copying other settings", func(c *config.Config) *string { return &c.Engines.Codex.BrowserBridgeHome }))
		}
		if config.Supports(name, config.UseRoles) {
			keys = append(keys, libcli.OptionalIntKey(b, prefix+"role_runs", "An optional safety cap on team role turns running on "+name+" at once, across every project; off by default", func(c *config.Config) **int { return &engine(c).RoleRuns }, 1, config.MaxRoleRuns))
		}
		if !config.Supports(name, config.UseUsage) {
			continue
		}
		keys = append(keys,
			libcli.OptionalIntKey(b, prefix+"usage_floor.5h_percent", "The share of the 5-hour window team roles leave unused; 0 turns it off", func(c *config.Config) **int { return &engine(c).UsageFloor.FiveHourPercent }, 0, 100),
			libcli.OptionalIntKey(b, prefix+"usage_floor.1w_percent", "The share of the weekly window team roles leave unused; 0 turns it off", func(c *config.Config) **int { return &engine(c).UsageFloor.WeekPercent }, 0, 100),
			libcli.OneOfKey(b, prefix+"on_unknown_usage", "Whether team roles carry on or wait while usage can't be read", func(c *config.Config) *string { return &engine(c).OnUnknownUsage }, []string{config.OnUnknownUsageAllow, config.OnUnknownUsagePause}),
		)
	}
	return append(keys, autopilotConfigKeys(o)...)
}

func boolKey(b libcli.ConfigBinding[config.Config], name, description string, field func(*config.Config) *bool) libcli.ConfigKey {
	return withValues(libcli.FieldKey(b, name, description, field, func(v string) (bool, error) {
		parsed, err := strconv.ParseBool(v)
		if err != nil {
			return false, output.Newf(output.FixableByAgent, "%s must be true or false, got %q", name, v)
		}
		return parsed, nil
	}, strconv.FormatBool), "true", "false")
}

func withValues(k libcli.ConfigKey, values ...string) libcli.ConfigKey {
	k.Values = values
	return k
}
