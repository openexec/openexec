package planner

import (
	"fmt"
	"slices"
	"strings"
)

// ProposalRule is shared by generation, review and refinement. The proposal
// fields are optional plan content; LintPlanProposals checks them against the
// condition IDs and evidence references a caller accepted.
const ProposalRule = `FOLLOW-UP PROPOSALS:
When, and only when, the intent asks for proposals, every task also carries:
"conditions" (array of the accepted condition IDs it serves, copied verbatim),
"expected" (the required behaviour), "actual" (what was observed instead),
"evidence" (array of the known evidence references that show it, copied
verbatim), "repository" (where the change is made), "target" (the file,
component or interface changed), "change" (the concrete change) and "verify"
(the check that shows the condition is met). The task's "id" and "depends_on"
identify and order the proposal. Never invent a condition ID or an evidence
reference. Keep these fields on every task that already has them. When the
intent does not ask for proposals, omit all of them.
`

// LintPlanProposals reports, keyed by task ID, each required proposal field a
// task is missing and each condition ID or evidence reference it names that
// the caller did not supply. Matching is exact. It does not judge wording:
// whether a change is vague is the plan reviewer's call.
func LintPlanProposals(plan *ProjectPlan, conditionIDs, evidenceRefs []string) map[string][]string {
	out := map[string][]string{}
	if plan == nil {
		return out
	}
	for _, story := range plan.Stories {
		for i, task := range story.Tasks {
			key := task.ID
			var issues []string
			missing := func(field string) { issues = append(issues, "missing "+field) }
			if strings.TrimSpace(task.ID) == "" {
				key = fmt.Sprintf("%s task %d", story.ID, i+1)
				missing("id")
			}
			list := func(field, noun string, values, known []string) {
				if len(values) == 0 {
					missing(field)
				}
				for _, v := range values {
					switch {
					case strings.TrimSpace(v) == "":
						missing(field)
					case !slices.Contains(known, v):
						issues = append(issues, fmt.Sprintf("%s %q was not supplied", noun, v))
					}
				}
			}
			text := func(field, value string) {
				if strings.TrimSpace(value) == "" {
					missing(field)
				}
			}
			list("conditions", "condition ID", task.Conditions, conditionIDs)
			text("expected", task.Expected)
			text("actual", task.Actual)
			list("evidence", "evidence reference", task.Evidence, evidenceRefs)
			text("repository", task.Repository)
			text("target", task.Target)
			text("change", task.Change)
			text("verify", task.Verify)
			if len(issues) != 0 {
				out[key] = append(out[key], issues...)
			}
		}
	}
	return out
}

func (t Task) hasProposal() bool {
	return len(t.Conditions) != 0 || len(t.Evidence) != 0 ||
		t.Expected+t.Actual+t.Repository+t.Target+t.Change+t.Verify != ""
}

// fillProposal gives dst each proposal field it does not state from src.
func fillProposal(dst *Task, src Task) {
	if len(dst.Conditions) == 0 {
		dst.Conditions = slices.Clone(src.Conditions)
	}
	if len(dst.Evidence) == 0 {
		dst.Evidence = slices.Clone(src.Evidence)
	}
	for _, f := range []struct {
		dst *string
		src string
	}{
		{&dst.Expected, src.Expected}, {&dst.Actual, src.Actual},
		{&dst.Repository, src.Repository}, {&dst.Target, src.Target},
		{&dst.Change, src.Change}, {&dst.Verify, src.Verify},
	} {
		if *f.dst == "" {
			*f.dst = f.src
		}
	}
}

// proposalTasks indexes a plan's proposal-carrying tasks by ID.
func proposalTasks(plan *ProjectPlan) map[string]Task {
	tasks := map[string]Task{}
	for _, s := range plan.Stories {
		for _, t := range s.Tasks {
			if t.hasProposal() {
				tasks[t.ID] = t
			}
		}
	}
	return tasks
}

// carryProposals keeps a task's proposal through a fix that returns the same
// task (ID and title) without it. A fix may replace a field, never erase it. A
// reused ID under another title is other work and inherits nothing.
func carryProposals(original, refined *ProjectPlan) {
	before := proposalTasks(original)
	for i := range refined.Stories {
		for j := range refined.Stories[i].Tasks {
			t := &refined.Stories[i].Tasks[j]
			if old, ok := before[t.ID]; ok && old.Title == t.Title {
				fillProposal(t, old)
			}
		}
	}
}
