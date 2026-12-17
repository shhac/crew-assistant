package work

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/shhac/lib-agent-harness/session"

	"github.com/shhac/crew-assistant/internal/core"
)

func callTool(t *testing.T, tools roleTools, name string, args map[string]string) session.ToolResult {
	t.Helper()
	raw, _ := json.Marshal(args)
	result, err := tools.Handler().CallTool(context.Background(), session.ToolCall{Name: name, Arguments: raw})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func toolNames(tools roleTools) []string {
	var out []string
	for _, d := range tools.Definitions() {
		out = append(out, d.Name)
	}
	return out
}

// A role sees its own project's tasks, filtered as it asks, and links only
// its own task, only as its role may, and only while its turn still counts.
func TestARoleSeesItsProjectsTasksAndLinksOnlyItsOwn(t *testing.T) {
	t.Parallel()
	a, p, first := loopApp(t, &scriptedRunner{}, "")
	ctx := context.Background()
	second, _ := a.Core.QueueTask(ctx, p.ID, core.TaskInput{Objective: "Write the follow-up", Criteria: []string{"Warm"}})
	third, _ := a.Core.QueueTask(ctx, p.ID, core.TaskInput{Objective: "Translate it", Criteria: []string{"Accurate"}})
	other, _ := a.Core.CreateProject(ctx, core.ProjectInput{Title: "Elsewhere", Template: "draft", Brief: core.BriefInput{Goal: "Other", Criteria: []string{"x"}}})
	hidden, _ := a.Core.QueueTask(ctx, other.ID, core.TaskInput{Objective: "Secret elsewhere", Criteria: []string{"x"}})

	researcher := a.toolsFor(first, core.RoleResearcher, core.Role{})
	if got := callTool(t, researcher, "list_tasks", map[string]string{"which": "", "related_to": "", "text": ""}); got.IsError || !strings.Contains(got.Content, second.ID) || strings.Contains(got.Content, hidden.ID) || !strings.Contains(got.Content, "(your task)") {
		t.Fatalf("list: %+v", got)
	}
	if got := callTool(t, researcher, "list_tasks", map[string]string{"which": "", "related_to": "", "text": "translate"}); !strings.Contains(got.Content, third.ID) || strings.Contains(got.Content, second.ID) {
		t.Fatalf("text filter: %s", got.Content)
	}
	if got := callTool(t, researcher, "read_task", map[string]string{"task_id": hidden.ID}); !got.IsError || strings.Contains(got.Content, "Secret") {
		t.Fatalf("read another project's task: %+v", got)
	}
	if got := callTool(t, researcher, "link_tasks", map[string]string{"relation": "depends_on", "other_task_id": second.ID}); got.IsError {
		t.Fatalf("link: %s", got.Content)
	}
	if got := callTool(t, researcher, "link_tasks", map[string]string{"relation": "relates_to", "other_task_id": hidden.ID}); !got.IsError || strings.Contains(got.Content, "Secret") {
		t.Fatalf("linked across projects: %+v", got)
	}
	if got := callTool(t, researcher, "list_tasks", map[string]string{"which": "", "related_to": second.ID, "text": ""}); !strings.Contains(got.Content, first.ID) || strings.Contains(got.Content, third.ID) {
		t.Fatalf("related filter: %s", got.Content)
	}
	if got := callTool(t, researcher, "read_task", map[string]string{"task_id": first.ID}); !strings.Contains(got.Content, "- depends on "+second.Ref+" ("+second.ID+")") {
		t.Fatalf("read shows links: %s", got.Content)
	}

	reviewer := a.toolsFor(second, core.RoleReviewer, core.Role{Member: "member-one"})
	if got := callTool(t, reviewer, "link_tasks", map[string]string{"relation": "depends_on", "other_task_id": third.ID}); !got.IsError {
		t.Fatal("a reviewer decided what a task waits for")
	}
	if got := callTool(t, reviewer, "link_tasks", map[string]string{"relation": "relates_to", "other_task_id": third.ID}); got.IsError {
		t.Fatalf("relates: %s", got.Content)
	}
	snap, _ := a.Core.Snapshot(ctx)
	if linkedSecond, _ := findTask(snap, p.ID, second.ID); linkedSecond.LinkedBy["relates_to:"+third.ID].By != "member:member-one" {
		t.Fatalf("mark %v", linkedSecond.LinkedBy)
	}

	// A role limited to related work can't take away what a task waits
	// for, even a link the team set.
	if got := callTool(t, reviewer, "unlink_tasks", map[string]string{"other_task_id": first.ID}); !got.IsError {
		t.Fatal("a reviewer released a task the researcher made wait")
	}
	if got := callTool(t, researcher, "unlink_tasks", map[string]string{"other_task_id": second.ID}); got.IsError {
		t.Fatalf("the researcher couldn't take back its own link: %s", got.Content)
	}

	pm := a.answerTools(p.ID, core.Role{Name: "Pim"})
	if names := toolNames(pm); strings.Join(names, " ") != "list_tasks read_task read_notes add_note" {
		t.Fatalf("a PM answering a question only leaves notes: %v", names)
	}

	a.StopTask(ctx, p.ID, third.ID)
	stale := a.toolsFor(third, core.RoleResearcher, core.Role{})
	stale.status = core.TaskResearching
	if got := callTool(t, stale, "link_tasks", map[string]string{"relation": "relates_to", "other_task_id": first.ID}); !got.IsError {
		t.Fatal("a stopped task's turn changed its links")
	}
}

// A role can name tasks by their readable IDs, which its tools show beside
// the canonical ones.
func TestARoleNamesTasksByTheirReadableIDs(t *testing.T) {
	t.Parallel()
	a, p, first := loopApp(t, &scriptedRunner{}, "")
	ctx := context.Background()
	second, _ := a.Core.QueueTask(ctx, p.ID, core.TaskInput{Objective: "Write the follow-up", Criteria: []string{"Warm"}})
	if second.Ref == "" {
		t.Fatal("the task has no readable ID")
	}
	researcher := a.toolsFor(first, core.RoleResearcher, core.Role{})
	if got := callTool(t, researcher, "link_tasks", map[string]string{"relation": "depends_on", "other_task_id": strings.ToLower(second.Ref)}); got.IsError {
		t.Fatalf("link by readable ID: %s", got.Content)
	}
	snap, _ := a.Core.Snapshot(ctx)
	if linked, _ := findTask(snap, p.ID, first.ID); len(linked.DependsOn) != 1 || linked.DependsOn[0] != second.ID {
		t.Fatalf("depends on %v", linked.DependsOn)
	}
	list := callTool(t, researcher, "list_tasks", map[string]string{"which": "", "related_to": second.Ref, "text": ""})
	if want := "- " + first.Ref + " (" + first.ID + ") (queued) (your task)"; !strings.Contains(list.Content, want) || !strings.Contains(list.Content, "[depends on "+second.Ref+" ("+second.ID+")]") {
		t.Fatalf("list: %s", list.Content)
	}
	if got := callTool(t, researcher, "read_task", map[string]string{"task_id": second.Ref}); got.IsError || !strings.HasPrefix(got.Content, second.Ref+" ("+second.ID+")") {
		t.Fatalf("read by readable ID: %+v", got)
	}
}

// Research alone looks outward, and decides what a task waits for; other
// roles only mark related work, and every turn can look tasks up.
func TestEachRoleGetsItsTools(t *testing.T) {
	t.Parallel()
	a, _, task := loopApp(t, &scriptedRunner{}, "")
	for status, want := range map[string]struct {
		web   bool
		tools []string
	}{
		core.TaskResearching: {true, []string{"list_tasks", "read_task", "read_notes", "link_tasks", "unlink_tasks", "edit_task", "add_note", "ask_teammate"}},
		core.TaskWriting:     {false, []string{"list_tasks", "read_task", "read_notes", "link_tasks", "unlink_tasks", "edit_task", "add_note", "ask_teammate"}},
		core.TaskReviewing:   {false, []string{"list_tasks", "read_task", "read_notes", "link_tasks", "unlink_tasks", "edit_task", "add_note", "ask_teammate"}},
	} {
		task.Status = status
		spec, cleanup, err := a.roleSpec(task, core.Role{Name: "Seat", Kinds: []string{core.RoleResearcher, core.RoleImplementer}, Engine: "claude"}, t.TempDir(), false, docsMedium{}, "prompt", nil)
		if err != nil {
			t.Fatal(err)
		}
		if cleanup != nil {
			cleanup()
		}
		var names []string
		for _, d := range spec.Tools {
			names = append(names, d.Name)
		}
		if spec.Web != want.web || strings.Join(names, " ") != strings.Join(want.tools, " ") || !strings.Contains(spec.Instructions, "list_tasks") || spec.Observer == nil {
			t.Errorf("%s: web %v tools %v", status, spec.Web, names)
		}
		link := spec.Tools[3].Description
		if (status == core.TaskResearching) != strings.Contains(link, "depends_on") {
			t.Errorf("%s may link as: %s", status, link)
		}
	}
}

// Every turn can call exactly the tools it is offered: whatever
// Definitions lists is taken, and any other name is refused as unknown.
func TestARoleCallsExactlyTheToolsItIsOffered(t *testing.T) {
	t.Parallel()
	a, p, task := loopApp(t, &scriptedRunner{}, "")
	code := &core.Playbook{Medium: core.MediumGit}
	designing := task
	designing.Status = core.TaskDesigning
	designing.Design = []core.DesignRequest{{ID: "design-1", N: 1}}
	variants := map[string]roleTools{
		"researcher":           a.toolsFor(task, core.RoleResearcher, core.Role{}),
		"proposing researcher": a.toolsFor(task, core.RoleResearcher, core.Role{}).proposing(code),
		"implementer":          a.toolsFor(task, core.RoleImplementer, core.Role{}),
		"reviewer":             a.toolsFor(task, core.RoleReviewer, core.Role{}),
		"QA":                   a.toolsFor(task, core.RoleQA, core.Role{}),
		"designer":             a.toolsFor(designing, core.RoleDesigner, core.Role{}),
		"PM":                   a.managerTools(p.ID, core.Role{}),
		"proposing PM":         a.managerTools(p.ID, core.Role{}).proposing(code),
		"answering PM":         a.answerTools(p.ID, core.Role{}),
		"proposing answering":  a.answerTools(p.ID, core.Role{}).proposing(code),
	}
	all := []string{"no_such_tool", "mark_owner_check", "list_owner_checks"}
	for _, tools := range variants {
		for _, name := range toolNames(tools) {
			if !slices.Contains(all, name) {
				all = append(all, name)
			}
		}
	}
	for variant, tools := range variants {
		offered := toolNames(tools)
		for _, name := range all {
			got := callTool(t, tools, name, map[string]string{})
			refused := got.IsError && got.Content == fmt.Sprintf("there is no tool %q", name)
			if refused == slices.Contains(offered, name) {
				t.Errorf("%s: %s offered %v, refused %v: %s", variant, name, slices.Contains(offered, name), refused, got.Content)
			}
		}
	}
}

// read_task shows a task's record, the files given for its current design,
// and the tasks it links to in its own project alone; a verdict on an older
// draft, or one whose question was answered, no longer counts.
func TestATaskBriefShowsItsRecordAndOnlyItsProjectsLinks(t *testing.T) {
	t.Parallel()
	near := core.Task{ID: "t-near", Ref: "CA-2", ProjectID: "p", Status: core.TaskQueued, Objective: "Near work"}
	far := core.Task{ID: "t-far", ProjectID: "elsewhere", Status: core.TaskQueued, Objective: "Secret elsewhere"}
	task := core.Task{
		ID: "t-1", Ref: "CA-1", ProjectID: "p", Status: core.TaskWriting, Stage: core.StageImplementing, Objective: "Write it",
		Criteria:      []string{"Warm"},
		Edits:         []core.TaskEdit{{By: "Rhea"}, {By: "Pim"}},
		DependsOn:     []string{near.ID},
		RelatesTo:     []string{far.ID},
		Plan:          &core.Plan{Summary: "Short and warm", Changes: []string{"Open with thanks"}, OutOfScope: []string{"Gifts"}},
		Design:        []core.DesignRequest{{ID: "d1", N: 1, Marked: true}, {ID: "d2", N: 2, Marked: true, Designer: "Dee", Input: "Cards"}},
		CurrentDesign: "d2",
		Revisions:     []core.Revision{{N: 1, Summary: "Old go"}, {N: 2, Summary: "First go"}},
		Verdicts: []core.Verdict{
			{Revision: 2, Role: core.RoleReviewer, Outcome: "fail", Summary: "Too long", Next: core.TaskWriting},
			{Revision: 2, Role: core.RoleQA, Outcome: "question", Summary: "Asked and answered", Answered: true},
			{Revision: 1, Role: core.RoleReviewer, Outcome: "pass", Summary: "Stale pass"},
		},
		Branch: "paul/thanks",
	}
	got := taskBrief(core.Snapshot{Tasks: []core.Task{task, near, far}}, "p", task, "- design 2 file: mock.svg\n")
	for _, want := range []string{
		"CA-1 (t-1) (" + core.TaskWriting + ", " + core.StageImplementing + "): Write it\n",
		"- criterion: Warm\n",
		"- title or requirements changed 2 times, last by Pim\n",
		"- depends on CA-2 (t-near) (" + core.TaskQueued + "): Near work\n",
		"Plan: Short and warm\n- change: Open with thanks\n- out of scope: Gifts\n",
		"Current design, the target: design 2 by Dee: Cards\n- design 2 file: mock.svg\n",
		"- superseded designs, not the target: 1\n",
		"Latest draft 2: First go\n- " + core.RoleReviewer + ": fail Too long\n  recommends " + core.TaskWriting + ": -\n",
		"Branch: paul/thanks\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	for _, unwanted := range []string{"Secret", "answered", "Stale", "Notes:", "Attachments:"} {
		if strings.Contains(got, unwanted) {
			t.Errorf("shows %q:\n%s", unwanted, got)
		}
	}
}

func TestATurnPlaysTheRoleItsStepCallsFor(t *testing.T) {
	t.Parallel()
	both := core.Role{Kinds: []string{core.RoleResearcher, core.RoleImplementer}}
	qa := core.Role{Kinds: []string{core.RoleQA}}
	for _, tc := range []struct {
		status string
		role   core.Role
		want   string
	}{
		{core.TaskResearching, both, core.RoleResearcher},
		{core.TaskDesigning, both, core.RoleDesigner},
		{core.TaskWriting, both, core.RoleImplementer},
		{core.TaskReviewing, qa, core.RoleQA},
		{core.TaskDeciding, qa, core.RoleQA},
		{core.TaskReviewing, core.Role{Kinds: []string{core.RoleReviewer}}, core.RoleReviewer},
		{core.TaskLanding, both, core.RoleImplementer},
		{core.TaskLanding, qa, core.RoleQA},
	} {
		if got := turnKind(core.Task{Status: tc.status}, tc.role); got != tc.want {
			t.Errorf("%s with %v: %s, want %s", tc.status, tc.role.Kinds, got, tc.want)
		}
	}
}
