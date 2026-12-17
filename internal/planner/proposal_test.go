package planner

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func proposalTask(id string, deps ...string) Task {
	return Task{
		ID: id, Title: "Reject empty carts " + id, DependsOn: deps,
		Conditions: []string{"C-1"}, Expected: "an empty cart is refused",
		Actual: "an empty cart is charged", Evidence: []string{"run:abc#4"},
		Repository: "shop", Target: "checkout/handler.go",
		Change: "return 422 before charging when the cart has no lines",
		Verify: "go test ./checkout -run TestEmptyCart",
	}
}

func proposalPlan(tasks ...Task) *ProjectPlan {
	return &ProjectPlan{
		Goals:   []Goal{{ID: "G-001", Title: "Checkout"}},
		Stories: []Story{{ID: "US-001", GoalID: "G-001", Title: "Checkout", Tasks: tasks}},
	}
}

type scripted struct {
	replies []string
	prompts []string
}

func (s *scripted) Complete(_ context.Context, prompt string) (string, error) {
	s.prompts = append(s.prompts, prompt)
	reply := s.replies[0]
	s.replies = s.replies[1:]
	return reply, nil
}

func planJSON(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestProposalFieldsSurviveParsingAndRoundTrip(t *testing.T) {
	reply := `{"goals":[{"id":"G-001","title":"g"}],"stories":[{"id":"US-001","title":"s","tasks":[
		{"id":"T-US-001-002","title":"x","depends_on":["T-US-001-001"],"conditions":["C-1","C-2"],
		"expected":"e","actual":"a","evidence":["run:abc#4"],"repository":"r","target":"t","change":"c","verify":"v"}]}]}`
	plan, err := New(&scripted{replies: []string{reply}}).GeneratePlan(context.Background(), "propose", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := Task{ID: "T-US-001-002", Title: "x", DependsOn: []string{"T-US-001-001"},
		Conditions: []string{"C-1", "C-2"}, Expected: "e", Actual: "a", Evidence: []string{"run:abc#4"},
		Repository: "r", Target: "t", Change: "c", Verify: "v"}
	if got := plan.Stories[0].Tasks[0]; !reflect.DeepEqual(got, want) {
		t.Fatalf("parsed %+v", got)
	}
	var again ProjectPlan
	if err := json.Unmarshal([]byte(planJSON(t, plan)), &again); err != nil {
		t.Fatal(err)
	}
	if got := again.Stories[0].Tasks[0]; !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip %+v", got)
	}
}

func TestTaskWithoutProposalSerializesAsBefore(t *testing.T) {
	got := planJSON(t, Task{ID: "T-US-001-001", Title: "x", DependsOn: []string{}})
	want := `{"id":"T-US-001-001","title":"x","description":"","technical_strategy":"","depends_on":[],"verification_script":""}`
	if got != want {
		t.Fatalf("serialized %s", got)
	}
}

func TestLintPlanProposalsAcceptsCompletePlans(t *testing.T) {
	conditions, evidence := []string{"C-1"}, []string{"run:abc#4"}
	for name, plan := range map[string]*ProjectPlan{
		"zero": proposalPlan(),
		"one":  proposalPlan(proposalTask("T-US-001-001")),
		"four": proposalPlan(proposalTask("T-US-001-001"), proposalTask("T-US-001-002", "T-US-001-001"),
			proposalTask("T-US-001-003"), proposalTask("T-US-001-004")),
	} {
		if got := LintPlanProposals(plan, conditions, evidence); len(got) != 0 {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestLintPlanProposalsReportsEachDefect(t *testing.T) {
	cases := map[string]struct {
		damage func(*Task)
		want   string
	}{
		"conditions":  {func(t *Task) { t.Conditions = nil }, "missing conditions"},
		"expected":    {func(t *Task) { t.Expected = "" }, "missing expected"},
		"actual":      {func(t *Task) { t.Actual = " \n" }, "missing actual"},
		"evidence":    {func(t *Task) { t.Evidence = []string{} }, "missing evidence"},
		"repository":  {func(t *Task) { t.Repository = "" }, "missing repository"},
		"target":      {func(t *Task) { t.Target = "" }, "missing target"},
		"change":      {func(t *Task) { t.Change = "" }, "missing change"},
		"verify":      {func(t *Task) { t.Verify = "" }, "missing verify"},
		"blank entry": {func(t *Task) { t.Conditions = []string{"C-1", ""} }, "missing conditions"},
		// Near misses of a supplied reference are not that reference.
		"unknown condition": {func(t *Task) { t.Conditions = []string{"C-1", "C-10"} }, `condition ID "C-10" was not supplied`},
		"unknown evidence":  {func(t *Task) { t.Evidence = []string{"run:abc#40"} }, `evidence reference "run:abc#40" was not supplied`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			bad := proposalTask("T-US-001-002")
			tc.damage(&bad)
			plan := proposalPlan(proposalTask("T-US-001-001"), bad)
			got := LintPlanProposals(plan, []string{"C-1"}, []string{"run:abc#4"})
			want := map[string][]string{"T-US-001-002": {tc.want}}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %v", got)
			}
		})
	}
	t.Run("id", func(t *testing.T) {
		got := LintPlanProposals(proposalPlan(proposalTask("")), []string{"C-1"}, []string{"run:abc#4"})
		if want := (map[string][]string{"US-001 task 1": {"missing id"}}); !reflect.DeepEqual(got, want) {
			t.Errorf("got %v", got)
		}
	})
}

func TestProposalFieldsSurviveRefinement(t *testing.T) {
	original := proposalPlan(proposalTask("T-US-001-001"), proposalTask("T-US-001-002"))
	// The fix drops one task's proposal, rewrites one field of it, and reuses
	// the other ID for different work.
	dropped := Task{ID: "T-US-001-001", Title: original.Stories[0].Tasks[0].Title, Change: "refuse with 409"}
	other := Task{ID: "T-US-001-002", Title: "Write documentation"}
	llm := &scripted{replies: []string{planJSON(t, proposalPlan(dropped, other).Stories)}}
	refined, err := New(llm).RefinePlan(context.Background(), "propose", original, &PlanReview{Assessment: "no"})
	if err != nil {
		t.Fatal(err)
	}
	want := proposalTask("T-US-001-001")
	want.Change = "refuse with 409"
	if got := refined.Stories[0].Tasks[0]; !reflect.DeepEqual(got, want) {
		t.Fatalf("refined %+v", got)
	}
	if got := refined.Stories[0].Tasks[1]; !reflect.DeepEqual(got, other) {
		t.Fatalf("other work inherited a proposal: %+v", got)
	}
	if !strings.Contains(llm.prompts[0], `"change":"return 422`) {
		t.Fatal("fix prompt does not show the current proposal")
	}
}

func TestProposalFieldsSurviveRetainedContinuation(t *testing.T) {
	retained := Story{ID: "US-001", GoalID: "G-001", Title: "Checkout",
		Tasks: []Task{{ID: "T-US-001-001", Title: "Persisted wording"}}}
	ledger := RetainedLedger{
		Goal:      func(string) (Goal, bool) { return Goal{}, false },
		Story:     func(id string) (Story, bool) { return retained, id == "US-001" },
		TaskStory: func(id string) (string, bool) { return "US-001", id == "T-US-001-001" },
		Taken:     func(id string) bool { return id == "US-001" || id == "T-US-001-001" },
		Conflicts: func(*ProjectPlan) map[string]bool { return map[string]bool{"US-001": true, "T-US-001-001": true} },
	}
	plan := proposalPlan(proposalTask("T-US-001-001"), proposalTask("T-US-001-002"))
	ContinueRetainedWork(plan, ledger)
	if len(plan.Stories) != 2 {
		t.Fatalf("stories %+v", plan.Stories)
	}
	want := proposalTask("T-US-001-001")
	want.Title, want.DependsOn = "Persisted wording", nil
	if got := plan.Stories[0].Tasks[0]; !reflect.DeepEqual(got, want) {
		t.Fatalf("continued %+v", got)
	}
	if got := plan.Stories[1].Tasks[0]; got.Change != want.Change || !reflect.DeepEqual(got.Evidence, want.Evidence) {
		t.Fatalf("new task %+v", got)
	}
	if retained.Tasks[0].hasProposal() {
		t.Fatal("the ledger's own story was mutated")
	}
}

func TestProposalFieldsSurviveIDRemapping(t *testing.T) {
	second := proposalTask("T-US-001-002", "T-US-001-001")
	second.Expected, second.Actual = "after T-US-001-001", "before T-US-001-001"
	second.Change, second.Verify = "extend T-US-001-001", "rerun T-US-001-001"
	second.Evidence = []string{"task:T-US-001-001"}
	plan := proposalPlan(proposalTask("T-US-001-001"), second)
	RemapPlanIDs(plan, ExistingLookup{
		GoalTitle:  func(string) (string, bool) { return "", false },
		StoryTitle: func(string) (string, bool) { return "", false },
		TaskExists: func(id string) bool { return id == "T-US-001-001" },
	})
	moved := plan.Stories[0].Tasks[0].ID
	if moved == "T-US-001-001" {
		t.Fatal("nothing was remapped")
	}
	got := plan.Stories[0].Tasks[1]
	want := second
	want.ID = got.ID
	want.DependsOn = []string{moved}
	want.Expected, want.Actual = "after "+moved, "before "+moved
	want.Change, want.Verify = "extend "+moved, "rerun "+moved
	// Evidence is the caller's reference and keeps its spelling.
	want.Evidence = []string{"task:T-US-001-001"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("remapped %+v", got)
	}
}

func TestSurgicalCompactionKeepsProposals(t *testing.T) {
	plan := proposalPlan(proposalTask("T-US-001-001"), proposalTask("T-US-001-002"))
	EnforceFastTrack(plan, "surgical", "")
	if len(plan.Stories[0].Tasks) != 2 {
		t.Fatalf("proposals were merged away: %+v", plan.Stories[0].Tasks)
	}
}

func TestPlanningAndReviewPromptsNameProposalFields(t *testing.T) {
	llm := &scripted{replies: []string{
		planJSON(t, proposalPlan()), planJSON(t, proposalPlan()),
		`{"approved":false,"assessment":"no"}`, planJSON(t, proposalPlan().Stories),
	}}
	p, ctx := New(llm), context.Background()
	_, _ = p.GeneratePlan(ctx, "propose", nil)
	_, _ = p.GenerateCompactPlan(ctx, "propose")
	_, _ = p.ReviewPlan(ctx, "propose", proposalPlan())
	_, _ = p.RefinePlan(ctx, "propose", proposalPlan(), &PlanReview{Assessment: "no"})
	if len(llm.prompts) != 4 {
		t.Fatalf("prompts %d", len(llm.prompts))
	}
	for i, prompt := range llm.prompts {
		for _, field := range []string{"conditions", "expected", "actual", "evidence", "repository", "target", "change", "verify"} {
			if !strings.Contains(prompt, `"`+field+`"`) {
				t.Errorf("prompt %d does not name %q", i, field)
			}
		}
		if strings.Contains(prompt, "%!") {
			t.Errorf("prompt %d has a format error", i)
		}
	}
	if !strings.Contains(llm.prompts[2], `vague, such as "improve checkout"`) {
		t.Error("review prompt does not reject a vague change")
	}
}
