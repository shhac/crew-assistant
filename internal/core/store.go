package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	_ "modernc.org/sqlite"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Store serializes mutations in-process and uses BEGIN IMMEDIATE to serialize
// other processes. Each mutation atomically records entities and audit events.
// stateSchema is the version of the state model this build reads and writes.
// Version 2 is the project-teams model; version 1 (unversioned) was the worker
// model it replaced. Version 3 makes pull requests a landing toggle rather
// than a way. Version 4 moves code settings to repositories and seats to
// teams, which projects name. State from an earlier version is upgraded on open, see
// migrations.go; state from a later one is refused, so an older build never
// reads, or writes back, a model it doesn't know.
const stateSchema = 4

// ErrStateSchema means the state file was written for a model this build
// can't read.
var ErrStateSchema = errors.New("state was written by an incompatible crew-assistant")

type Store struct {
	db             *sql.DB
	autopilotNudge chan struct{}
	mu             sync.Mutex
	stateDirectory string
	temporaryState bool
}
type diskState struct {
	PMChats []PMChatMessage `json:"pm_chats,omitempty"`
	// Schema names the state model that wrote this document. Only the current
	// model is ever read: an earlier one is upgraded first, on open.
	Schema            int             `json:"schema"`
	ChatCheckpoint    ChatCheckpoint  `json:"chat_checkpoint,omitempty"`
	ChatSession       *ChatSession    `json:"chat_session,omitempty"`
	ConversationID    string          `json:"conversation_id,omitempty"`
	Conversations     []Conversation  `json:"conversations,omitempty"`
	ChatTurns         []ChatTurn      `json:"chat_turns,omitempty"`
	ChatHold          *ChatHold       `json:"chat_hold,omitempty"`
	ChatQueueRevision int             `json:"chat_queue_revision,omitempty"`
	Events            map[string]bool `json:"events"`
	Snapshot          Snapshot        `json:"snapshot"`
	ModelCalls        map[string]int  `json:"model_calls"`
	ModelWindows      map[string]int  `json:"model_windows,omitempty"`
}

func Open(path string) (*Store, error) {
	var stateDirectory string
	temporaryState := path == ":memory:"
	if temporaryState {
		var err error
		stateDirectory, err = os.MkdirTemp("", "crew-assistant-state-")
		if err != nil {
			return nil, err
		}
		canonical, err := filepath.EvalSymlinks(stateDirectory)
		if err != nil {
			os.RemoveAll(stateDirectory)
			return nil, err
		}
		stateDirectory = canonical
		defer func() {
			if temporaryState {
				os.RemoveAll(stateDirectory)
			}
		}()
	}
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return nil, err
		}
		f.Close()
		if err = os.Chmod(path, 0600); err != nil {
			return nil, err
		}
		canonical, err := filepath.EvalSymlinks(path)
		if err != nil {
			return nil, err
		}
		path, err = filepath.Abs(canonical)
		if err != nil {
			return nil, err
		}
		stateDirectory = filepath.Dir(path)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	// Turn steps sit beside the state rather than in it: they are many and
	// large, and only the member panel that asks for them reads them.
	_, err = db.Exec(`PRAGMA busy_timeout=5000; PRAGMA journal_mode=WAL; CREATE TABLE IF NOT EXISTS state (id INTEGER PRIMARY KEY CHECK(id=1), payload TEXT NOT NULL, version INTEGER NOT NULL DEFAULT 1);
		CREATE TABLE IF NOT EXISTS turn_steps (id INTEGER PRIMARY KEY AUTOINCREMENT, task_id TEXT NOT NULL, seat TEXT NOT NULL, turn TEXT NOT NULL, item TEXT NOT NULL, payload TEXT NOT NULL, UNIQUE(turn, item));
		CREATE TABLE IF NOT EXISTS decision_evaluations (decision_id TEXT PRIMARY KEY, resolved_at TEXT NOT NULL, payload TEXT NOT NULL);
		CREATE TABLE IF NOT EXISTS team_turns (id TEXT PRIMARY KEY, project_id TEXT NOT NULL, task_id TEXT NOT NULL, member_id TEXT NOT NULL, claim_token TEXT NOT NULL, admitted_at TEXT NOT NULL, payload TEXT NOT NULL);
		CREATE INDEX IF NOT EXISTS team_turns_task ON team_turns(task_id, admitted_at, id);
		CREATE INDEX IF NOT EXISTS team_turns_member ON team_turns(member_id, admitted_at, id);
		CREATE INDEX IF NOT EXISTS team_turns_claim ON team_turns(claim_token);
		CREATE TABLE IF NOT EXISTS autopilot_events (id TEXT PRIMARY KEY, kind TEXT NOT NULL, project_id TEXT NOT NULL, task_id TEXT NOT NULL, occurred_at TEXT NOT NULL, status TEXT NOT NULL, payload TEXT NOT NULL);
        CREATE INDEX IF NOT EXISTS autopilot_events_kind_time ON autopilot_events(kind,occurred_at);
        CREATE INDEX IF NOT EXISTS autopilot_events_pending ON autopilot_events(status,occurred_at,id);
        CREATE TABLE IF NOT EXISTS autopilot_event_deliveries (event_id TEXT NOT NULL, function_id TEXT NOT NULL, status TEXT NOT NULL, attempts INTEGER NOT NULL, retry_at TEXT NOT NULL, detail TEXT NOT NULL, PRIMARY KEY(event_id,function_id));
        CREATE TABLE IF NOT EXISTS autopilot_notifications (key TEXT PRIMARY KEY, attempts INTEGER NOT NULL, retry_at TEXT NOT NULL, sent INTEGER NOT NULL, reported INTEGER NOT NULL DEFAULT 0);
        CREATE TABLE IF NOT EXISTS autopilot_progress (key TEXT PRIMARY KEY, seq INTEGER NOT NULL);
        CREATE TABLE IF NOT EXISTS autopilot_digests (local_date TEXT PRIMARY KEY, from_seq INTEGER NOT NULL, to_seq INTEGER NOT NULL, created_at TEXT NOT NULL);
        CREATE TABLE IF NOT EXISTS autopilot_actions (id TEXT PRIMARY KEY, source TEXT NOT NULL UNIQUE, project_id TEXT NOT NULL, task_id TEXT NOT NULL, status TEXT NOT NULL, payload TEXT NOT NULL);
        CREATE INDEX IF NOT EXISTS autopilot_actions_pending ON autopilot_actions(status,id);
        CREATE TABLE IF NOT EXISTS autopilot_audit (seq INTEGER PRIMARY KEY AUTOINCREMENT, action_id TEXT NOT NULL, project_id TEXT NOT NULL, task_id TEXT NOT NULL, payload TEXT NOT NULL);
        CREATE INDEX IF NOT EXISTS autopilot_audit_action_seq ON autopilot_audit(action_id,seq);
        CREATE INDEX IF NOT EXISTS turn_steps_task ON turn_steps(task_id, seat, id);`)
	if err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{db: db, autopilotNudge: make(chan struct{}, 1), stateDirectory: stateDirectory, temporaryState: temporaryState}
	if err = s.upgrade(context.Background(), path); err != nil {
		db.Close()
		return nil, err
	}
	if err = s.backfillDecisionEvaluations(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	if err = s.update(context.Background(), func(v *Snapshot) error {
		for i := range v.Projects {
			if err := s.prepareProject(&v.Projects[i]); err != nil {
				return err
			}
		}
		backfillRefs(v)
		return nil
	}); err != nil {
		db.Close()
		return nil, err
	}
	temporaryState = false
	return s, nil
}
func (s *Store) Close() error {
	err := s.db.Close()
	if s.temporaryState {
		return errors.Join(err, os.RemoveAll(s.stateDirectory))
	}
	return err
}
func emptyState() Snapshot {
	return Snapshot{Projects: []Project{}, Repositories: []Repository{}, Teams: []Team{}, Tasks: []Task{}, Decisions: []Decision{}, Messages: []Message{}, Memories: []Memory{}, Activity: []Activity{}, Integrations: []Integration{}, Members: []Member{}, Events: map[string]bool{}, ModelCalls: map[string]int{}}
}
func readState(ctx context.Context, conn *sql.Conn) (Snapshot, error) {
	v, _, err := readStored(ctx, conn)
	return v, err
}

// readStored is the state with the payload it was read from, so an update
// can tell whether it changed anything.
func readStored(ctx context.Context, conn *sql.Conn) (Snapshot, string, error) {
	var data string
	err := conn.QueryRowContext(ctx, "SELECT payload FROM state WHERE id=1").Scan(&data)
	if err == sql.ErrNoRows {
		return emptyState(), "", nil
	}
	if err != nil {
		return Snapshot{}, "", err
	}
	d := diskState{Snapshot: emptyState()}
	if err = json.Unmarshal([]byte(data), &d); err != nil {
		return Snapshot{}, "", fmt.Errorf("decode durable state: %w", err)
	}
	if d.Schema != stateSchema {
		return Snapshot{}, "", fmt.Errorf("%w: found schema %d, this build reads %d", ErrStateSchema, d.Schema, stateSchema)
	}
	d.Snapshot.ChatCheckpoint = d.ChatCheckpoint
	d.Snapshot.ChatSession = d.ChatSession
	d.Snapshot.ConversationID = d.ConversationID
	d.Snapshot.Conversations = d.Conversations
	d.Snapshot.PMChats = d.PMChats
	d.Snapshot.ChatTurns = d.ChatTurns
	d.Snapshot.ChatHold = d.ChatHold
	d.Snapshot.ChatQueueRevision = d.ChatQueueRevision
	d.Snapshot.Events = d.Events
	if d.Snapshot.Events == nil {
		d.Snapshot.Events = map[string]bool{}
	}
	d.Snapshot.ModelCalls = d.ModelCalls
	if d.Snapshot.ModelCalls == nil {
		d.Snapshot.ModelCalls = map[string]int{}
	}
	d.Snapshot.ModelWindows = d.ModelWindows
	foldLegacyKinds(&d.Snapshot)
	foldPlanner(&d.Snapshot)
	resolvePlaybooks(&d.Snapshot)
	deriveStages(&d.Snapshot)
	headLegacyLearnings(&d.Snapshot)
	return d.Snapshot, data, nil
}
func (s *Store) Snapshot(ctx context.Context) (Snapshot, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	defer conn.Close()
	return readState(ctx, conn)
}
func (s *Store) update(ctx context.Context, fn func(*Snapshot) error) error {
	return s.updateTransaction(ctx, func(v *Snapshot, _ *sql.Conn) error { return fn(v) })
}

// updateTransaction keeps local effects and their durable receipts in one commit.
func (s *Store) updateTransaction(ctx context.Context, fn func(*Snapshot, *sql.Conn) error) error {
	s.mu.Lock()
	committed := false
	defer func() {
		s.mu.Unlock()
		if committed {
			select {
			case s.autopilotNudge <- struct{}{}:
			default:
			}
		}
	}()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	defer conn.ExecContext(context.Background(), "ROLLBACK")
	state, payload, err := readStored(ctx, conn)
	if err != nil {
		return err
	}
	// A turn whose claim has gone changes nothing; see claims.go.
	if err = checkFence(ctx, &state); err != nil {
		return err
	}
	before := captureAutopilotState(state)
	resolved := map[string]bool{}
	for _, d := range state.Decisions {
		resolved[d.ID] = d.Status == DecisionResolved
	}
	derived := derivedPlaybooks(state)
	if err = fn(&state, conn); err != nil {
		return err
	}
	if err = rederivePlaybooks(&state, derived); err != nil {
		return err
	}
	for _, d := range state.Decisions {
		if !resolved[d.ID] {
			if err := keepDecisionEvaluation(ctx, conn, d); err != nil {
				return err
			}
		}
	}
	deriveStages(&state)
	// A task's status can pass through a value within one change; checking
	// here, not by polling, means a wake waiting on it never misses it.
	settleTaskWakes(&state, time.Now().UTC())
	inserted := false
	if err := captureAutopilotEvents(ctx, conn, before, state, time.Now().UTC(), &inserted); err != nil {
		return err
	}
	stored := state
	stored.AfterLanding = nil
	stored.Tasks = withoutRefs(state.Tasks)
	stored.Projects = withoutPlaybooks(state.Projects)
	data, err := json.Marshal(diskState{PMChats: state.PMChats, Schema: stateSchema, ChatCheckpoint: state.ChatCheckpoint, ChatSession: state.ChatSession, ConversationID: state.ConversationID, Conversations: state.Conversations, ChatTurns: state.ChatTurns, ChatHold: state.ChatHold, ChatQueueRevision: state.ChatQueueRevision, Snapshot: stored, ModelCalls: state.ModelCalls, ModelWindows: state.ModelWindows, Events: state.Events})
	if err != nil {
		return err
	}
	// The loop looks at the work every few seconds and mostly changes
	// nothing; the whole state is not written again to say so. Whatever else
	// the change kept in this transaction is still committed.
	if string(data) != payload {
		if _, err = conn.ExecContext(ctx, "INSERT INTO state(id,payload) VALUES(1,?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload,version=version+1", string(data)); err != nil {
			return err
		}
	}
	_, err = conn.ExecContext(ctx, "COMMIT")
	committed = err == nil && inserted
	return err
}
