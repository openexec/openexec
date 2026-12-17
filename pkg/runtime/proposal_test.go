package runtime

import "testing"

func TestLintPlanProposalsIsExported(t *testing.T) {
	plan := &ProjectPlan{Stories: []PlanStory{{ID: "US-001", Tasks: []PlanTask{{
		ID: "T-US-001-001", Conditions: []string{"C-1"}, Expected: "e", Actual: "a",
		Evidence: []string{"ref"}, Repository: "r", Target: "t", Change: "c", Verify: "v",
	}}}}}
	if got := LintPlanProposals(plan, []string{"C-1"}, []string{"ref"}); len(got) != 0 {
		t.Fatalf("complete plan: %v", got)
	}
	if got := LintPlanProposals(plan, nil, []string{"ref"}); len(got["T-US-001-001"]) != 1 {
		t.Fatalf("unsupplied condition: %v", got)
	}
}
