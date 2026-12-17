package planner

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Negative controls for the proposal check and the reused-boundary rule: each
// case removes one check with `go test -overlay`, leaving the tree untouched,
// and the named tests must then fail on their own assertions.
func TestRejectionsFailWithoutTheirCheck(t *testing.T) {
	const lint, boundary = "TestLintPlanProposalsReportsEachDefect", "TestHumanBoundaryReusedIDKeepsBoundaryUnlessSameDecision"
	type control struct {
		name, file, check, removed, pkg, test string
		fails                                 []string // subtests; none means the test itself
	}
	const planner = "./internal/planner"
	field := func(name, call string, fails ...string) control {
		return control{name, "proposal.go", call, "", planner, lint, fails}
	}
	controls := []control{
		field("id", `missing("id")`, "id"),
		field("conditions", `list("conditions", "condition ID", task.Conditions, conditionIDs)`, "conditions", "blank_entry", "unknown_condition"),
		field("expected", `text("expected", task.Expected)`, "expected"),
		field("actual", `text("actual", task.Actual)`, "actual"),
		field("evidence", `list("evidence", "evidence reference", task.Evidence, evidenceRefs)`, "evidence", "unknown_evidence"),
		field("repository", `text("repository", task.Repository)`, "repository"),
		field("target", `text("target", task.Target)`, "target"),
		field("change", `text("change", task.Change)`, "change"),
		field("verify", `text("verify", task.Verify)`, "verify"),
		{"empty list", "proposal.go", "len(values) == 0", "false", planner, lint, []string{"conditions", "evidence"}},
		{"blank entry", "proposal.go", `case strings.TrimSpace(v) == "":`, "case false:", planner, lint, []string{"blank_entry"}},
		{"unsupplied reference", "proposal.go", "case !slices.Contains(known, v):", "case false:", planner, lint, []string{"unknown_condition", "unknown_evidence"}},
		{"exported findings", "proposal.go", "out[key] = append(out[key], issues...)", "_ = key", "./pkg/runtime", "TestLintPlanProposalsIsExported", nil},
		{"vague change", "prompt.go", `vague, such as "improve checkout"`, "unclear", planner, "TestPlanningAndReviewPromptsNameProposalFields", nil},
		{"same reason", "human_boundary.go", "!known[t.ID] && strings.TrimSpace(t.DecisionReason) == reason", "!known[t.ID]", planner, boundary, []string{"unrelated_question", "reworded_reason"}},
		{"one boundary per reason", "human_boundary.go", "sharing != 1", "sharing == 0", planner, boundary, []string{"two_boundaries_share_the_reason", "removed_boundaries_are_not_folded_together"}},
		{"one candidate", "human_boundary.go", "matches != 1", "matches == 0", planner, boundary, []string{"two_candidates_for_one_reason"}},
		{"same reference", "human_boundary.go", "match.DecisionRef != boundary.DecisionRef", "false", planner, boundary, []string{"same_reason_other_reference", "removed_boundary_is_not_another_reference"}},
		{"retained dependent", "human_boundary.go", `return fmt.Errorf("refinement removed task %s around a retained human boundary", t.ID)`, `_ = fmt.Sprint(); continue`, planner, boundary, []string{"dependent_cannot_be_removed"}},
	}
	for _, c := range controls {
		t.Run(c.name, func(t *testing.T) {
			source, err := filepath.Abs(c.file)
			if err != nil {
				t.Fatal(err)
			}
			code, err := os.ReadFile(source)
			if err != nil {
				t.Fatal(err)
			}
			if n := strings.Count(string(code), c.check); n != 1 {
				t.Fatalf("check appears %d times: %s", n, c.check)
			}
			dir := t.TempDir()
			mutated, overlay := filepath.Join(dir, c.file), filepath.Join(dir, "overlay.json")
			replace, err := json.Marshal(map[string]any{"Replace": map[string]string{source: mutated}})
			if err != nil {
				t.Fatal(err)
			}
			for path, data := range map[string][]byte{mutated: []byte(strings.Replace(string(code), c.check, c.removed, 1)), overlay: replace} {
				if err := os.WriteFile(path, data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command("go", "test", "-overlay="+overlay, c.pkg, "-run", "^"+c.test+"$", "-count=1", "-v")
			cmd.Dir = filepath.Join("..", "..")
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("%s still passes without the check:\n%s", c.test, out)
			}
			want := []string{"--- FAIL: " + c.test}
			for _, sub := range c.fails {
				want = append(want, "--- FAIL: "+c.test+"/"+sub+" ")
			}
			for _, line := range want {
				if !strings.Contains(string(out), line) {
					t.Fatalf("missing %q:\n%s", line, out)
				}
			}
			t.Logf("without the check: %s", strings.Join(want, "; "))
		})
	}
}
