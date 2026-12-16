// Package core owns durable coordination records and deterministic authority checks.
package core

import (
	"time"

	"github.com/shhac/crew-assistant/internal/config"
)

// Assistant is the assistant in the seat. With no one seated it has no id,
// and the default name and face.
type Assistant struct {
	Engine string `json:"engine,omitempty"`
	// ID is the seated assistant's profile.
	ID          string        `json:"id,omitempty"`
	Name        string        `json:"name"`
	Personality string        `json:"personality"`
	Theme       string        `json:"theme"`
	Avatar      config.Avatar `json:"avatar"`
	// AvatarSVG is the avatar drawn, for the dashboard's tab icon and chat.
	AvatarSVG string `json:"avatar_svg,omitempty"`
	Drawing   bool   `json:"drawing,omitempty"`
	DrawError string `json:"draw_error,omitempty"`
}

// AssistantProfile is one of the owner's assistant profiles, as the
// dashboard shows it: the config's profile with its face drawn, and the
// drawing status the app fills in.
type AssistantProfile struct {
	config.AssistantProfile
	AvatarSVG string `json:"avatar_svg,omitempty"`
	Drawing   bool   `json:"drawing,omitempty"`
	DrawError string `json:"draw_error,omitempty"`
}

// Project is an ongoing area of the owner's work: what it is for (its brief),
// how its work gets done (its playbook) and where it lives. Its playbook is
// put together from its own settings, the repository it works in and the
// team that staffs it; see effective.go.
type Project struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// TitleRenamed says the owner has named the project, so a source
	// refresh leaves its title alone.
	TitleRenamed       bool               `json:"title_renamed,omitempty"`
	TitleRevision      uint64             `json:"title_revision,omitempty"`
	OperatorPermission OperatorPermission `json:"operator_permission"`
	// Prefix starts the readable IDs of the project's tasks, as CA does
	// CA-12; NextTask is the number the next task gets. A number is never
	// given twice. See refs.go.
	Prefix   string `json:"prefix"`
	NextTask int    `json:"next_task,omitempty"`
	Status   string `json:"status"`
	Paused   bool   `json:"paused,omitempty"`
	// LandingPaused holds the project's changes from landing, as for a
	// code freeze, while the rest of its work goes on.
	LandingPaused *LandingPause `json:"landing_paused,omitempty"`
	// Release holds the pending release; Releases keeps the latest successful releases.
	Release  *ReleaseRun     `json:"release,omitempty"`
	Releases []ReleaseRecord `json:"releases,omitempty"`
	Brief    Brief           `json:"brief"`
	// Playbook is how the project's work gets done as everything reads it:
	// Settings with the repository's code settings and the team's seats laid
	// over them, and the project's seat overrides applied. It is derived
	// whenever state is read or changed, and never stored; change the part's
	// owner instead.
	Playbook *Playbook `json:"playbook,omitempty"`
	// Settings is the project's own part of its playbook: landing, release,
	// limits, skills and delivery. Without a team its seats are here too, and
	// without a repository its code settings.
	Settings *Playbook `json:"settings,omitempty"`
	// Team is the team that staffs the project, if any; SeatOverrides adjust
	// its seats for this project only.
	Team          string         `json:"team,omitempty"`
	SeatOverrides []SeatOverride `json:"seat_overrides,omitempty"`
	// Scope is the repositories, and the code areas in them, the project
	// expects to touch. Its work happens in the first.
	Scope             Scope    `json:"scope,omitzero"`
	Directories       []string `json:"directories"`
	ScratchDirectory  string   `json:"scratch_directory"`
	SourceID          string   `json:"source_id,omitempty"`
	SourceDescription string   `json:"source_description,omitempty"`
	// Linear is optional intake through the owner's configured CLI account.
	Linear *LinearLink `json:"linear,omitempty"`
	// LinearVersion invalidates pending reads, including after unlink/relink.
	LinearVersion int `json:"linear_version,omitempty"`
	// LinearImported keeps globally unique issue IDs, independently of account aliases.
	LinearImported []string `json:"linear_imported,omitempty"`
	// Landed is the project's most recently delivered code change. Other work
	// in the project catches up with it before it is delivered.
	Landed *Landing `json:"landed,omitempty"`
	// OrderedBy says who last set the to-do order: the owner, the assistant
	// or the team's PM. Owner and assistant orders express the owner's
	// priorities; the PM may change them for a stated reason.
	OrderedBy string    `json:"ordered_by,omitempty"`
	OrderedAt time.Time `json:"ordered_at,omitempty"`
	// PMDue asks the team's PM to look at the to-do list again, after
	// something that changes it: work queued, planned or finished.
	PMDue bool `json:"pm_due,omitempty"`
	// SeatRotation remembers the last first-round claimant per role (and
	// checker group). Schedule advances it only when a claim is taken.
	SeatRotation map[string]string `json:"seat_rotation,omitempty"`
	// PMDirection is what the owner told the PM, for its next look.
	PMDirection string `json:"pm_direction,omitempty"`
	// PRChoices are tasks that started with pull requests, since turned off,
	// whose PM is to choose whether they carry on with them.
	PRChoices []string `json:"pr_choices,omitempty"`
	// Claims are the project's own steps a seat has taken and not yet
	// finished, such as the PM's look at the to-do list; Attempt numbers
	// them, and only goes up. See claims.go.
	Claims    []Claim   `json:"claims,omitempty"`
	Attempt   int       `json:"attempt,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Who set a project's to-do order.
const (
	OrderedByOwner     = "owner"
	OrderedByAssistant = "assistant"
	OrderedByPM        = "pm"
)

// Landing is one delivered code change: the commit and the branch it went to.
type Landing struct {
	TaskID    string    `json:"task_id"`
	Objective string    `json:"objective"`
	Commit    string    `json:"commit"`
	Branch    string    `json:"branch"`
	At        time.Time `json:"at"`
}

// How a decision was closed. Only DispositionChoice can approve, stop or
// retry a task; DispositionCustom is the owner's own words.
const (
	DispositionChoice     = "choice"
	DispositionCustom     = "custom"
	DispositionDismissed  = "dismissed"
	DispositionCompleted  = "completed"
	DispositionSuperseded = "superseded"
)

// Decision kinds. A choice is an ordinary decision; the rest hold a task.
const (
	DecisionChoice   = "choice"
	DecisionDelivery = "delivery"
	// DecisionUpdate holds an update to an open pull request that changes
	// what runs or instructs on the owner's side.
	DecisionUpdate     = "update"
	DecisionQuestion   = "question"
	DecisionEscalation = "escalation"
	DecisionFailure    = "failure"
	// DecisionReadyForReview asks whether a draft pull request, with
	// nothing else left for the team, is marked ready for review.
	DecisionReadyForReview = "ready-for-review"
	// DecisionOutsideThreads asks who answers review threads from people
	// outside the repository, once they are all that holds a pull request.
	DecisionOutsideThreads = "outside-threads"
)

// Decision statuses.
const (
	DecisionOpen      = "open"
	DecisionResolved  = "resolved"
	DecisionDismissed = "dismissed"
)

type Decision struct {
	// LoopReport is the evidence shown for this decision, not detector history.
	LoopReport *LoopReport `json:"loop_report,omitempty"`

	// Acceptance applies only to the work shown when the decision opened.
	// Applied and FollowUpID make applying that choice replay-safe.
	Revision         int    `json:"revision,omitempty"`
	BriefVersion     int    `json:"brief_version,omitempty"`
	TextVersion      int    `json:"text_version,omitempty"`
	Applied          bool   `json:"applied,omitempty"`
	FollowUpID       string `json:"follow_up_id,omitempty"`
	AnsweredBy       string `json:"answered_by,omitempty"`
	Disposition      string `json:"disposition,omitempty"`
	ResolutionReason string `json:"resolution_reason,omitempty"`
	ID               string `json:"id"`
	ProjectID        string `json:"project_id,omitempty"`
	// TaskID and Kind tie a decision to the task it holds.
	TaskID         string   `json:"task_id,omitempty"`
	Kind           string   `json:"kind,omitempty"`
	Title          string   `json:"title"`
	Context        string   `json:"context"`
	Recommendation string   `json:"recommendation"`
	Choices        []string `json:"choices"`
	Status         string   `json:"status"`
	Answer         string   `json:"answer,omitempty"`
	// Run is the recipe a DecisionRunRecipe proposes.
	Run *RunRecipe `json:"run,omitempty"`
	// FollowUp is the task an escalation queues if the owner accepts the
	// draft and follows up, exactly as the owner was shown it; OwnerStep is
	// the requirement a decision proposes leaving to the owner after the
	// change lands. See owner_steps.go.
	FollowUp   *TaskInput  `json:"follow_up,omitempty"`
	Split      *OwnerSplit `json:"split,omitempty"`
	OwnerStep  *OwnerStep  `json:"owner_step,omitempty"`
	CreatedAt  time.Time   `json:"created_at"`
	ResolvedAt *time.Time  `json:"resolved_at,omitempty"`
	BlockerID  string      `json:"blocker_id,omitempty"`
	// Claim is the step a DecisionHeldClaim or DecisionQuietTurn is about.
	Claim string `json:"claim,omitempty"`
}

// Approves reports a decision whose approval lets the task's change go out.
func (d Decision) Approves() bool {
	return d.Kind == DecisionDelivery || d.Kind == DecisionUpdate
}

type Message struct {
	ID      string `json:"id"`
	Role    string `json:"role"`
	Content string `json:"content"`
	// Origin marks a user-role message the daemon wrote, such as a wake-up,
	// so neither the owner nor the model mistakes it for the owner's words.
	Origin    string    `json:"origin,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// Memory separates a durable preference from a time-sensitive observation so a
// stale fact is not read as a standing instruction. Kind and Source are empty
// for anything recorded before they existed; that is reported as uncategorized
// rather than guessed at. Correcting a memory supersedes it and keeps the
// original, so the record of what was believed is never silently rewritten.
type Memory struct {
	ID           string    `json:"id"`
	Key          string    `json:"key"`
	Content      string    `json:"content"`
	Kind         string    `json:"kind,omitempty"`
	Source       string    `json:"source,omitempty"`
	Supersedes   string    `json:"supersedes,omitempty"`
	SupersededAt time.Time `json:"superseded_at,omitempty"`
	UpdatedAt    time.Time `json:"updated_at"`
	// Assistant is the profile a memory an assistant kept about itself
	// belongs to; only that assistant reads it. Empty is a memory about the
	// owner, which every assistant shares.
	Assistant string `json:"assistant,omitempty"`
}
type Activity struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id,omitempty"`
	// TaskID is the task an entry is about, where it is about one.
	TaskID    string    `json:"task_id,omitempty"`
	Kind      string    `json:"kind"`
	Summary   string    `json:"summary"`
	CreatedAt time.Time `json:"created_at"`
}

type Integration struct {
	ID string `json:"id"`
	// ProjectID links a connection to the project it serves, where one does.
	// The dashboard shows a capacity hold beside the work it holds up, and
	// that relationship is the daemon's to state rather than the browser's to
	// reassemble from an identifier convention.
	ProjectID string `json:"project_id,omitempty"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Detail    string `json:"detail,omitempty"`
}
type PendingOperation struct {
	ID        string `json:"id"`
	Summary   string `json:"summary"`
	ProjectID string `json:"project_id,omitempty"`
}

type Snapshot struct {
	ExternalCallbacks []ExternalCallback `json:"-"`
	// Retirement survives member deletion; historical seats remain intact.
	RetiredSpriteMembers []string               `json:"retired_sprite_members,omitempty"`
	EnginePauses         map[string]EnginePause `json:"engine_pauses,omitempty"`
	Update               UpdateStatus           `json:"update,omitzero"`
	Upgrade              *UpgradeProgress       `json:"upgrade,omitempty"`
	Rollback             *RollbackStatus        `json:"rollback,omitempty"`
	ChatCheckpoint       ChatCheckpoint         `json:"-"`
	// ChatSession is the current conversation's model session.
	ChatSession *ChatSession `json:"-"`
	// ConversationID names the conversation Messages holds; Conversations
	// are the ones archived by /new and /clear.
	ConversationID    string             `json:"-"`
	Conversations     []Conversation     `json:"-"`
	PMChats           []PMChatMessage    `json:"-"`
	ChatTurns         []ChatTurn         `json:"-"`
	ChatHold          *ChatHold          `json:"-"`
	ChatQueueRevision int                `json:"-"`
	PendingOperations []PendingOperation `json:"pending_operations"`
	Events            map[string]bool    `json:"-"`
	Assistant         Assistant          `json:"assistant"`
	Assistants        []AssistantProfile `json:"assistants,omitempty"`
	Projects          []Project          `json:"projects"`
	Repositories      []Repository       `json:"repositories"`
	Teams             []Team             `json:"teams"`
	Tasks             []Task             `json:"tasks"`
	AfterLanding      []OutstandingCheck `json:"after_landing,omitempty"` // Derived on service reads; never stored.
	Decisions         []Decision         `json:"decisions"`
	Messages          []Message          `json:"messages"`
	Memories          []Memory           `json:"memories"`
	Activity          []Activity         `json:"activity"`
	Integrations      []Integration      `json:"integrations"`
	Members           []Member           `json:"members"`
	Paused            bool               `json:"paused"`
	// Stopping says the daemon is finishing the work in progress before it
	// stops; nothing new starts. It is the running daemon's, never stored.
	Stopping bool `json:"stopping,omitempty"`
	// Turns are the roles at work right now, as the running daemon sees
	// them; never stored.
	Turns      []Turn         `json:"turns,omitempty"`
	Wakes      []Wake         `json:"wakes,omitempty"`
	ModelCalls map[string]int `json:"-"`
	// ModelWindows are the context windows, in tokens, the providers have
	// stated for each engine's models, keyed by ModelKey.
	ModelWindows map[string]int `json:"-"`
}
type ProjectInput struct {
	Directories       []string   `json:"directories"`
	Title             string     `json:"title"`
	Brief             BriefInput `json:"brief"`
	Template          string     `json:"template"`
	SourceID          string     `json:"source_id,omitempty"`
	SourceDescription string     `json:"source_description,omitempty"`
}

type DecisionInput struct {
	// LoopEvidence marks a research-limit decision, not an ordinary new question.
	LoopEvidence bool `json:"-"`
	// Against fences a checked continuation before stamping current versions.
	Against        *DecisionVersions `json:"-"`
	ProjectID      string            `json:"project_id,omitempty"`
	Title          string            `json:"title"`
	Context        string            `json:"context"`
	Recommendation string            `json:"recommendation"`
	Choices        []string          `json:"choices"`
	// FollowUp and OwnerStep are what a task decision's choices act on; only
	// the loop sets them. See Decision.
	FollowUp  *TaskInput `json:"-"`
	OwnerStep *OwnerStep `json:"-"`
}

type DecisionVersions struct {
	Revision, Brief, Text int
}

// ProjectPaused reports whether coordination is held for this project.
func (s Snapshot) ProjectPaused(id string) bool {
	for _, p := range s.Projects {
		if p.ID == id {
			return p.Paused
		}
	}
	return false
}
