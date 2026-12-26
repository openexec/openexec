package planner

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func boundaryPlan() *ProjectPlan {
	return &ProjectPlan{Stories: []Story{{ID: "S", Title: "Deliver", Tasks: []Task{
		{ID: "prepare", Mode: TaskModeAFK},
		{ID: "decide", Mode: TaskModeHITL, DecisionReason: "Owner must grant production access", DecisionRef: "decision:access", DependsOn: []string{"prepare"}},
		{ID: "apply", Mode: TaskModeAFK, DependsOn: []string{"decide"}},
		{ID: "independent", Mode: TaskModeAFK},
	}}}}
}

func TestHumanBoundaryCompactionKeepsPreparationAndDependencies(t *testing.T) {
	plan := boundaryPlan()
	before, _ := json.Marshal(plan)
	EnforceFastTrack(plan, "surgical", "greenfield")
	after, _ := json.Marshal(plan)
	if string(before) != string(after) {
		t.Fatal("compaction changed boundary or independent preparation")
	}
}

func TestHumanBoundaryReviewRequiresConcreteReason(t *testing.T) {
	for _, reason := range []string{"", "   ", "Owner must choose the data retention period"} {
		plan := boundaryPlan()
		plan.Stories[0].Tasks[1].DecisionReason = reason
		review, err := New(&mockProvider{response: `{"approved":true,"assessment":"reviewed"}`}).ReviewPlan(context.Background(), "intent", plan)
		if err != nil {
			t.Fatal(err)
		}
		if review.Approved != (strings.TrimSpace(reason) != "") {
			t.Fatalf("unjustified approval: %+v", review)
		}
	}
}

func TestHumanBoundaryRefinementCannotRemoveOrAuthorizeRetainedWork(t *testing.T) {
	// Rewording or detaching a retained boundary is undone; removing retained
	// work is refused. Either way the owner is asked exactly what was planned.
	for _, change := range []string{"mode", "delete", "edge", "reference", "action", "unchanged", "legacy", "independent"} {
		t.Run(change, func(t *testing.T) {
			original, next := boundaryPlan(), boundaryPlan()
			switch change {
			case "mode":
				next.Stories[0].Tasks[1].Mode = TaskModeAFK
			case "delete":
				next.Stories[0].Tasks = next.Stories[0].Tasks[2:]
			case "edge":
				next.Stories[0].Tasks[2].DependsOn = nil
			case "reference":
				next.Stories[0].Tasks[1].DecisionRef = "unrelated"
			case "action":
				next.Stories[0].Tasks[1].Description = "Perform a different effect"
			case "independent":
				next.Stories[0].Tasks = next.Stories[0].Tasks[:3]
			case "legacy":
				original.Stories[0].Tasks[1].DecisionReason = ""
				original.Stories[0].Tasks[1].DecisionRef = ""
				next.Stories[0].Tasks[1] = original.Stories[0].Tasks[1]
			}
			raw, _ := json.Marshal(next)
			got, err := New(&mockProvider{response: string(raw)}).RefinePlan(context.Background(), "intent", original, &PlanReview{Assessment: "improve verification"})
			if change == "delete" {
				if err == nil {
					t.Fatalf("refinement removed retained work: %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			tasks := got.Stories[0].Tasks
			if !reflect.DeepEqual(tasks[1], original.Stories[0].Tasks[1]) {
				t.Fatalf("boundary not restored: %+v", tasks[1])
			}
			if !reflect.DeepEqual(tasks[2].DependsOn, []string{"decide"}) {
				t.Fatalf("edge not restored: %v", tasks[2].DependsOn)
			}
		})
	}
}

func TestHumanBoundaryRefinementMayCorrectTheBoundaryStrategy(t *testing.T) {
	// Review refused a retained acceptance task's strategy; the refinement
	// that corrects it must reach review instead of the original wording.
	original, next := boundaryPlan(), boundaryPlan()
	original.Stories[0].Tasks[1].TechnicalStrategy = "Use safe_commit for preparatory changes."
	next.Stories[0].Tasks[1].TechnicalStrategy = "Consume the owner's decision; make no commits."
	next.Stories[0].Tasks[1].Description = "Reworded"
	raw, _ := json.Marshal(next)
	got, err := New(&mockProvider{response: string(raw)}).RefinePlan(context.Background(), "intent", original, &PlanReview{Assessment: "remove safe_commit from the acceptance task"})
	if err != nil {
		t.Fatal(err)
	}
	task := got.Stories[0].Tasks[1]
	if task.TechnicalStrategy != "Consume the owner's decision; make no commits." {
		t.Fatalf("corrected strategy replaced by the refused one: %q", task.TechnicalStrategy)
	}
	if task.Description != original.Stories[0].Tasks[1].Description || task.DecisionReason != original.Stories[0].Tasks[1].DecisionReason {
		t.Fatalf("owner-facing boundary not restored: %+v", task)
	}
}

func TestHumanBoundaryMetadataRoundTrip(t *testing.T) {
	task := boundaryPlan().Stories[0].Tasks[1]
	raw, _ := json.Marshal(task)
	var restored Task
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	want := map[string]interface{}{"mode": "hitl", "decision_reason": task.DecisionReason, "decision_ref": task.DecisionRef}
	if !reflect.DeepEqual(restored.ExecutionMetadata(), want) {
		t.Fatal("decision metadata lost")
	}
}

func TestHumanBoundaryRuleSharedAcrossPlannerPrompts(t *testing.T) {
	for _, prompt := range []string{StoryGenerationPrompt, CompactStoryGenerationPrompt, StoryReviewPrompt, StoryFixPrompt} {
		if !strings.Contains(prompt, HumanBoundaryRule) {
			t.Fatal("planner path lacks shared rule")
		}
	}
}

func TestHumanBoundaryRefinementMayMergeWorkBeyondTheBoundary(t *testing.T) {
	// Owner acceptance at the end of a plan is connected to nearly every task.
	// A review asking to merge an implementation task with its verification
	// must be satisfiable; only the boundary and its direct neighbours stay.
	chain := func() *ProjectPlan {
		return &ProjectPlan{Stories: []Story{{ID: "S", Title: "Deliver", Tasks: []Task{
			{ID: "implement", Mode: TaskModeAFK},
			{ID: "verify", Mode: TaskModeAFK, DependsOn: []string{"implement"}},
			{ID: "integrate", Mode: TaskModeAFK, DependsOn: []string{"verify"}},
			{ID: "accept", Mode: TaskModeHITL, DecisionReason: "Owner accepts the delivered settings", DependsOn: []string{"integrate"}},
		}}}}
	}
	original, next := chain(), chain()
	next.Stories[0].Tasks = []Task{
		{ID: "implement", Mode: TaskModeAFK},
		{ID: "integrate", Mode: TaskModeAFK, DependsOn: []string{"implement"}},
		original.Stories[0].Tasks[3],
	}
	raw, _ := json.Marshal(next)
	got, err := New(&mockProvider{response: string(raw)}).RefinePlan(context.Background(), "intent", original, &PlanReview{Assessment: "merge implementation and verification"})
	if err != nil {
		t.Fatal(err)
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("refined plan invalid: %v", err)
	}
	if deps := got.Stories[0].Tasks[1].DependsOn; !reflect.DeepEqual(deps, []string{"implement"}) {
		t.Fatalf("edge to merged-away work restored: %v", deps)
	}

	// Removing the work the owner decides on is still refused.
	next = chain()
	next.Stories[0].Tasks = []Task{next.Stories[0].Tasks[0], next.Stories[0].Tasks[1], {ID: "accept", Mode: TaskModeHITL, DecisionReason: "Owner accepts the delivered settings", DependsOn: []string{"verify"}}}
	raw, _ = json.Marshal(next)
	// Dropping the boundary's automatic direct dependency is accepted; the
	// boundary itself is unchanged.
	got, err = New(&mockProvider{response: string(raw)}).RefinePlan(context.Background(), "intent", chain(), &PlanReview{Assessment: "drop integration"})
	if err != nil {
		t.Fatal(err)
	}
	if b := got.Stories[0].Tasks[2]; b.Mode != TaskModeHITL || b.DecisionReason != "Owner accepts the delivered settings" {
		t.Fatalf("boundary changed: %+v", b)
	}
}

func TestHumanBoundaryRefinementMayRenumberTheBoundaryStory(t *testing.T) {
	// Review c7e97959 on fotoyks: the repair plan reused story ids already
	// committed on the branch, review asked for fresh ids, and refinement
	// returned owner acceptance unchanged as US-019. That is not removal.
	plan := func(story string, reason string) *ProjectPlan {
		id := func(n string) string { return "T-" + story + "-" + n }
		return &ProjectPlan{Stories: []Story{
			{ID: "US-010", Title: "Build", Tasks: []Task{{ID: "T-US-010-001", Mode: TaskModeAFK}}},
			{ID: story, Title: "Goal Validation", DependsOn: []string{"US-010"}, Tasks: []Task{
				{ID: id("001"), Mode: TaskModeAFK},
				{ID: id("002"), Mode: TaskModeAFK, DependsOn: []string{id("001")}},
				{ID: id("003"), Mode: TaskModeHITL, DecisionReason: reason, Description: "Owner accepts", DependsOn: []string{id("001"), id("002")}},
			}},
		}}
	}
	const reason = "Accepting the result is the owner's decision"
	refine := func(next *ProjectPlan) (*ProjectPlan, error) {
		raw, _ := json.Marshal(next)
		return New(&mockProvider{response: string(raw)}).RefinePlan(context.Background(), "intent", plan("US-009", reason), &PlanReview{Assessment: "story ids collide with earlier commits"})
	}

	next := plan("US-019", reason)
	next.Stories[1].Tasks[2].Description = "Reworded"
	next.Stories[1].Tasks[2].DependsOn = []string{"T-US-019-002"}
	got, err := refine(next)
	if err != nil {
		t.Fatal(err)
	}
	accept := got.Stories[1].Tasks[2]
	if accept.ID != "T-US-019-003" || accept.Description != "Owner accepts" {
		t.Fatalf("renumbered boundary not kept as planned: %+v", accept)
	}
	if !reflect.DeepEqual(accept.DependsOn, []string{"T-US-019-002", "T-US-019-001"}) {
		t.Fatalf("edge not restored under the new ids: %v", accept.DependsOn)
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("refined plan invalid: %v", err)
	}

	// A renumbered story whose decision changed is a different boundary.
	if got, err := refine(plan("US-019", "Owner approves a production release")); err == nil {
		t.Fatalf("changed decision accepted as a renumbering: %+v", got)
	}
	// Two candidates for the same decision is a guess, not a renumbering.
	twice := plan("US-019", reason)
	twice.Stories[0].Tasks = append(twice.Stories[0].Tasks, Task{ID: "T-US-010-002", Mode: TaskModeHITL, DecisionReason: reason})
	if got, err := refine(twice); err == nil {
		t.Fatalf("ambiguous renumbering accepted: %+v", got)
	}
	// Goal 10a38d05 on fotoyks, after the fix above: refinement renumbered the
	// story and its preparation but kept the boundary's own id, T-US-009-003,
	// inside US-019.
	kept := plan("US-019", reason)
	kept.Stories[1].Tasks[2].ID = "T-US-009-003"
	got, err = refine(kept)
	if err != nil {
		t.Fatalf("boundary kept under its own id in a renumbered story refused: %v", err)
	}
	accept = got.Stories[1].Tasks[2]
	if accept.ID != "T-US-009-003" || accept.Description != "Owner accepts" || !reflect.DeepEqual(accept.DependsOn, []string{"T-US-019-001", "T-US-019-002"}) {
		t.Fatalf("moved boundary not kept as planned: %+v", accept)
	}
	// Moving it is still not dropping the work it decides on.
	keptDropped := plan("US-019", reason)
	keptDropped.Stories[1].Tasks = keptDropped.Stories[1].Tasks[2:]
	keptDropped.Stories[1].Tasks[0].ID, keptDropped.Stories[1].Tasks[0].DependsOn = "T-US-009-003", nil
	if got, err := refine(keptDropped); err == nil {
		t.Fatalf("moved boundary dropped its dependencies: %+v", got)
	}
	// Renumbering must not drop the work the owner decides on.
	dropped := plan("US-019", reason)
	dropped.Stories[1].Tasks = dropped.Stories[1].Tasks[1:]
	dropped.Stories[1].Tasks[0].DependsOn = nil
	if got, err := refine(dropped); err == nil {
		t.Fatalf("renumbering dropped the boundary's dependency: %+v", got)
	}
}

func TestHumanBoundaryRuleForbidsReviewDeletingRetainedHumanTasks(t *testing.T) {
	for _, prompt := range []string{StoryReviewPrompt, StoryFixPrompt} {
		if !strings.Contains(prompt, "never to delete it") || !strings.Contains(prompt, "refinement keeps every retained HITL task") {
			t.Fatal("prompt lacks the no-deletion instruction for retained human tasks")
		}
	}
}

// Goal 09a204a4, run f22b8c26: human tasks moved to US-016 while the automatic
// neighbour stayed in US-009; the guard reported the neighbour removed.
func TestHumanBoundaryRefinementMayMoveHumanTasksOutOfASplitStory(t *testing.T) {
	const r3, r4 = "Owner runs the user study", "Owner records the study result"
	original := func() *ProjectPlan {
		return &ProjectPlan{Stories: []Story{
			{ID: "US-009", Title: "Study", Tasks: []Task{
				{ID: "T-US-009-001", Mode: TaskModeAFK},
				{ID: "T-US-009-002", Mode: TaskModeAFK, DependsOn: []string{"T-US-009-001", "T-US-009-003", "T-US-009-004"}},
				{ID: "T-US-009-003", Mode: TaskModeHITL, DecisionReason: r3, DecisionRef: "decision:study", Description: "Run study", DependsOn: []string{"T-US-009-001"}},
				{ID: "T-US-009-004", Mode: TaskModeHITL, DecisionReason: r4, Description: "Record result", DependsOn: []string{"T-US-009-003"}},
			}},
			{ID: "US-013", Title: "Other", Tasks: []Task{
				{ID: "T-US-013-001", Mode: TaskModeAFK},
				{ID: "T-US-013-004", Mode: TaskModeHITL, DecisionReason: "Owner accepts", DependsOn: []string{"T-US-013-001"}},
			}},
		}}
	}
	split := func() *ProjectPlan {
		p := original()
		hum := append([]Task(nil), p.Stories[0].Tasks[2:]...)
		p.Stories[0].Tasks = p.Stories[0].Tasks[:2]
		p.Stories = append(p.Stories, Story{ID: "US-016", Title: "Human study", DependsOn: []string{"US-009"}, Tasks: hum})
		return p
	}
	refine := func(next *ProjectPlan) (*ProjectPlan, error) {
		raw, _ := json.Marshal(next)
		return New(&mockProvider{response: string(raw)}).RefinePlan(context.Background(), "intent", original(), &PlanReview{Assessment: "split the human work"})
	}

	t.Run("split accepted and restored", func(t *testing.T) {
		next := split()
		// Reworded / detached metadata must be restored on the moved tasks.
		h := &next.Stories[2].Tasks[0]
		h.Description, h.DecisionRef = "x", ""
		next.Stories[2].Tasks[1].DependsOn = nil
		next.Stories[0].Tasks[1].DependsOn = []string{"T-US-009-001"}
		got, err := refine(next)
		if err != nil {
			t.Fatalf("split refused: %v", err)
		}
		if len(got.Stories[0].Tasks) != 2 || got.Stories[0].Tasks[1].ID != "T-US-009-002" {
			t.Fatalf("automatic neighbour not retained in US-009: %+v", got.Stories[0].Tasks)
		}
		if !reflect.DeepEqual(got.Stories[0].Tasks[1].DependsOn, []string{"T-US-009-001", "T-US-009-003", "T-US-009-004"}) {
			t.Fatalf("neighbour dependency on human task lost: %v", got.Stories[0].Tasks[1].DependsOn)
		}
		want := original().Stories[0].Tasks[2:]
		if !reflect.DeepEqual(got.Stories[2].Tasks, want) {
			t.Fatalf("moved human tasks not restored:\n got %+v\nwant %+v", got.Stories[2].Tasks, want)
		}
	})

	t.Run("clean split keeps human tasks and neighbour edges and validates", func(t *testing.T) {
		got, err := refine(split())
		if err != nil {
			t.Fatalf("split refused: %v", err)
		}
		if !reflect.DeepEqual(got.Stories[2].Tasks, original().Stories[0].Tasks[2:]) {
			t.Fatalf("human tasks changed: %+v", got.Stories[2].Tasks)
		}
		if got.Stories[0].Tasks[1].ID != "T-US-009-002" ||
			!reflect.DeepEqual(got.Stories[0].Tasks[1].DependsOn, []string{"T-US-009-001", "T-US-009-003", "T-US-009-004"}) {
			t.Fatalf("neighbour not retained with its human edge: %+v", got.Stories[0].Tasks)
		}
		if err := got.Validate(); err != nil {
			t.Fatalf("refined plan invalid: %v", err)
		}
	})

	// Near miss: a new story tied only through a task edge is still a split.
	t.Run("split tied by a task edge only", func(t *testing.T) {
		tied := split()
		tied.Stories[2].DependsOn = nil
		if _, err := refine(tied); err != nil {
			t.Fatalf("split tied by a task edge refused: %v", err)
		}
	})

	// Real deletions and unsafe changes stay refused. Each case names the
	// error its own guard raises, so removing that guard fails that case even
	// when another guard would still refuse the plan.
	cases := map[string]struct {
		mutate func(p *ProjectPlan)
		want   string
	}{
		"delete human task":             {func(p *ProjectPlan) { p.Stories[2].Tasks = p.Stories[2].Tasks[:1] }, "refinement removed task T-US-009-004"},
		"delete automatic neighbour":    {func(p *ProjectPlan) { p.Stories[0].Tasks = p.Stories[0].Tasks[:1] }, "refinement removed task T-US-009-002"},
		"delete T-US-013-004":           {func(p *ProjectPlan) { p.Stories[1].Tasks = p.Stories[1].Tasks[:1] }, "refinement removed task T-US-013-004"},
		"remove story with retained":    {func(p *ProjectPlan) { p.Stories = p.Stories[1:] }, "refinement removed task T-US-009-001"},
		"remove story holding retained": {func(p *ProjectPlan) { p.Stories = append(p.Stories[:1], p.Stories[2:]...) }, "refinement removed story US-013"},
		"ambiguous duplicate id": {func(p *ProjectPlan) {
			p.Stories[0].Tasks = append(p.Stories[0].Tasks, p.Stories[2].Tasks[0])
		}, "ambiguous across the plan"},
		"duplicate id inside one story": {func(p *ProjectPlan) {
			p.Stories[2].Tasks = append(p.Stories[2].Tasks, p.Stories[2].Tasks[0])
		}, "ambiguous across the plan"},
		"moved into unrelated existing story": {func(p *ProjectPlan) {
			p.Stories[1].Tasks = append(p.Stories[1].Tasks, p.Stories[2].Tasks[1])
			p.Stories[2].Tasks = p.Stories[2].Tasks[:1]
		}, "into unrelated story US-013"},
		"moved into unrelated new story": {func(p *ProjectPlan) {
			p.Stories[2].DependsOn = nil
			p.Stories[2].ID = "US-017"
			p.Stories[2].Tasks[0].DependsOn = nil
			p.Stories[2].Tasks[1].DependsOn = nil
		}, "into unrelated new story US-017"},
		"changed identity with two candidates": {func(p *ProjectPlan) {
			a, b := p.Stories[2].Tasks[0], p.Stories[2].Tasks[0]
			a.ID, b.ID = "T-US-016-001", "T-US-016-002"
			p.Stories[2].Tasks = []Task{a, b, p.Stories[2].Tasks[1]}
		}, "refinement removed task T-US-009-003"},
		"changed identity": {func(p *ProjectPlan) {
			p.Stories[2].Tasks[0].ID, p.Stories[2].Tasks[0].DecisionReason = "T-US-016-001", "Something else"
		}, "refinement removed task T-US-009-003"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			p := split()
			c.mutate(p)
			got, err := refine(p)
			if err == nil {
				t.Fatalf("accepted: %+v", got)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("refused for another reason: %v (want %q)", err, c.want)
			}
		})
	}
}

// Rahoitettava run 53fff42c (supervisor addendum 0, events 32/40/43). The
// original US-016 holds AFK T-US-016-001 and HITL T-US-016-002; US-017 holds
// AFK T-US-017-001 and HITL T-US-017-002.
func TestHumanBoundaryRefinementRahoitettava53fff42cShapes(t *testing.T) {
	const r16, r17 = "Owner runs user sessions", "Owner confirms the pricing sheet"
	original := func() *ProjectPlan {
		return &ProjectPlan{Stories: []Story{
			{ID: "US-016", Title: "A", Tasks: []Task{
				{ID: "T-US-016-001", Mode: TaskModeAFK},
				{ID: "T-US-016-002", Mode: TaskModeHITL, DecisionReason: r16, Description: "Sessions", DependsOn: []string{"T-US-016-001"}},
			}},
			{ID: "US-017", Title: "B", Tasks: []Task{
				{ID: "T-US-017-001", Mode: TaskModeAFK},
				{ID: "T-US-017-002", Mode: TaskModeHITL, DecisionReason: r17, DependsOn: []string{"T-US-017-001"}},
			}},
		}}
	}
	refine := func(next *ProjectPlan) (*ProjectPlan, error) {
		raw, _ := json.Marshal(next)
		return New(&mockProvider{response: string(raw)}).RefinePlan(context.Background(), "intent", original(), &PlanReview{Assessment: "separate the human work"})
	}

	t.Run("US-016 human task renumbered to US-020 by exact reason while US-016 survives", func(t *testing.T) {
		p := original()
		p.Stories[0].Tasks = p.Stories[0].Tasks[:1]
		p.Stories = append(p.Stories, Story{ID: "US-020", Title: "C", Tasks: []Task{
			{ID: "T-US-020-001", Mode: TaskModeHITL, DecisionReason: r16, Description: "reworded"},
			{ID: "T-US-020-002", Mode: TaskModeAFK, DependsOn: []string{"T-US-020-001"}},
		}})
		got, err := refine(p)
		if err != nil {
			t.Fatalf("refused: %v", err)
		}
		hum := got.Stories[2].Tasks[0]
		if hum.Mode != TaskModeHITL || hum.DecisionReason != r16 || hum.Description != "Sessions" ||
			!reflect.DeepEqual(hum.DependsOn, []string{"T-US-016-001"}) {
			t.Fatalf("renumbered boundary not restored: %+v", hum)
		}
		if !reflect.DeepEqual(got.Stories[2].Tasks[1].DependsOn, []string{"T-US-020-001"}) {
			t.Fatalf("dependent lost its edge: %+v", got.Stories[2].Tasks[1])
		}
	})

	// A distinct cause, not covered by this fix: reworded reason text means the
	// exact-reason match cannot identify the moved boundary, so it is refused as
	// removed rather than guessed. Filed as separate work; pinned here.
	t.Run("US-017 human task with reworded reason is refused, not guessed", func(t *testing.T) {
		p := original()
		p.Stories[1].Tasks = p.Stories[1].Tasks[:1]
		p.Stories = append(p.Stories, Story{ID: "US-021", Title: "D", Tasks: []Task{
			{ID: "T-US-021-001", Mode: TaskModeHITL, DecisionReason: "Owner signs off pricing"},
		}})
		_, err := refine(p)
		if err == nil || !strings.Contains(err.Error(), "refinement removed task T-US-017-002") {
			t.Fatalf("want removal refusal, got %v", err)
		}
	})
}

func TestHumanBoundaryRefinementMayDropADependentTheTerminusNoLongerNeeds(t *testing.T) {
	// Siivous 37a752ba: HITL T-US-058-002, dependent T-US-058-003 carrying a
	// premise the review asked to remove from the terminus.
	plan := func() *ProjectPlan {
		return &ProjectPlan{Stories: []Story{{ID: "US-058", Title: "Terminus", Tasks: []Task{
			{ID: "T-US-058-001", Mode: TaskModeAFK},
			{ID: "T-US-058-002", Mode: TaskModeHITL, DecisionReason: "Owner grants access", Description: "Grant access", DependsOn: []string{"T-US-058-001"}},
			{ID: "T-US-058-003", Title: "Record premise", Description: "Record the premise in the Console", Mode: TaskModeAFK, VerificationScript: "go test ./premise", DependsOn: []string{"T-US-058-002"}},
			{ID: "T-US-058-004", Mode: TaskModeAFK, DependsOn: []string{"T-US-058-003"}},
		}}}}
	}
	reviewing := func(review *PlanReview, next *ProjectPlan) (*ProjectPlan, error) {
		raw, _ := json.Marshal(next)
		return New(&mockProvider{response: string(raw)}).RefinePlan(context.Background(), "intent", plan(), review)
	}
	refine := func(next *ProjectPlan) (*ProjectPlan, error) {
		return reviewing(&PlanReview{Assessment: "drop the Console-record premise", KeyIssues: json.RawMessage(`["remove T-US-058-003 from the terminus"]`)}, next)
	}

	next := plan()
	tasks := next.Stories[0].Tasks
	// The refinement itself makes 004 take over 003's place behind the answer.
	next.Stories[0].Tasks = []Task{tasks[0], tasks[1], {ID: "T-US-058-004", Mode: TaskModeAFK, Description: "Terminus. Record the premise in the Console", VerificationScript: "go test ./premise", DependsOn: []string{"T-US-058-001", "T-US-058-002"}}}
	got, err := refine(next)
	if err != nil {
		t.Fatalf("legitimate removal refused: %v", err)
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("refined plan invalid: %v", err)
	}
	gt := got.Stories[0].Tasks
	if len(gt) != 3 || gt[1].Mode != TaskModeHITL || gt[1].DecisionReason != "Owner grants access" {
		t.Fatalf("HITL task not intact: %+v", gt)
	}
	if want := []string{"T-US-058-001", "T-US-058-002"}; !reflect.DeepEqual(gt[2].DependsOn, want) {
		t.Fatalf("terminus must keep waiting for the answer: %v", gt[2].DependsOn)
	}

	// Accident: the dependent vanishes and nothing waited on it.
	next = plan()
	next.Stories[0].Tasks = next.Stories[0].Tasks[:2]
	if got, err := refine(next); err == nil {
		t.Fatalf("leaf dependent dropped without trace: %+v", got)
	}
	// Dangling edge to the removed task is not a rewire.
	next = plan()
	next.Stories[0].Tasks = []Task{tasks[0], tasks[1], tasks[3]}
	if got, err := refine(next); err == nil {
		t.Fatalf("edge to removed task accepted: %+v", got)
	}
	// A new task still pointing at the removed ID is a dangling edge too.
	next = plan()
	next.Stories[0].Tasks = []Task{tasks[0], tasks[1],
		{ID: "T-US-058-004", Mode: TaskModeAFK, DependsOn: []string{"T-US-058-001"}},
		{ID: "T-US-058-005", Mode: TaskModeAFK, DependsOn: []string{"T-US-058-003"}}}
	if got, err := refine(next); err == nil {
		t.Fatalf("new task kept an edge to the removed task: %+v", got)
	}
	// Accidental drop: 003 vanishes, 004 is merely detached from it and nothing
	// takes 003's place behind the answer. The outcome is the same whatever the
	// review says, naming the ID or not: the plan structure decides.
	next = plan()
	next.Stories[0].Tasks = []Task{tasks[0], tasks[1], {ID: "T-US-058-004", Mode: TaskModeAFK, DependsOn: []string{"T-US-058-001"}}}
	for name, review := range map[string]*PlanReview{
		"silent":    {Assessment: "tighten the acceptance criteria"},
		"near-miss": {Assessment: "T-US-058-0031 is too broad", KeyIssues: json.RawMessage(`["T-US-058-0030"]`)},
		"mention":   {Assessment: "T-US-058-003 touches files out of order", KeyIssues: json.RawMessage(`["preserve T-US-058-003"]`)},
		"request":   {Assessment: "drop it", KeyIssues: json.RawMessage(`["remove T-US-058-003 from the terminus"]`)},
	} {
		_, err := reviewing(review, next)
		if err == nil || !strings.Contains(err.Error(), "refinement removed task T-US-058-003 around a retained human boundary") {
			t.Fatalf("%s review: accidental drop not refused as removal: %v", name, err)
		}
	}
	// Replacement by a new task that waits on the answer; the survivor that
	// waited on 003 keeps waiting for the answer and nothing dangles.
	next = plan()
	next.Stories[0].Tasks = []Task{tasks[0], tasks[1],
		{ID: "T-US-058-005", Mode: TaskModeAFK, Description: "Record the premise in the Console", VerificationScript: "go test ./premise", DependsOn: []string{"T-US-058-002"}},
		{ID: "T-US-058-004", Mode: TaskModeAFK, DependsOn: []string{"T-US-058-005"}}}
	got, err = reviewing(&PlanReview{Assessment: "silent about ids"}, next)
	if err != nil {
		t.Fatalf("replaced dependent refused: %v", err)
	}
	if err := got.Validate(); err != nil {
		t.Fatalf("refined plan invalid: %v", err)
	}
	if gt := got.Stories[0].Tasks; len(gt) != 4 || !slices.Contains(gt[3].DependsOn, "T-US-058-002") || !slices.Contains(gt[3].DependsOn, "T-US-058-005") {
		t.Fatalf("survivor lost the answer gate: %+v", gt)
	}
	// Same graph, unrelated work: 005 waits on the answer exactly as 003 did and
	// 004 waits on 005, but 005 carries other work. Matching edges prove nothing,
	// so the drop stays refused, whatever the review says about the ID.
	for name, review := range map[string]*PlanReview{
		"silent":  {Assessment: "silent about ids"},
		"mention": {Assessment: "T-US-058-003 is too broad", KeyIssues: json.RawMessage(`["remove T-US-058-003"]`)},
	} {
		for label, other := range map[string]Task{
			"other script": {ID: "T-US-058-005", Mode: TaskModeAFK, VerificationScript: "go test ./unrelated", DependsOn: []string{"T-US-058-002"}},
			"no content":   {ID: "T-US-058-005", Mode: TaskModeAFK, DependsOn: []string{"T-US-058-002"}},
			// A script is not work: unrelated tasks share one.
			"same script, other work": {ID: "T-US-058-005", Mode: TaskModeAFK, Description: "Rotate the audit log", VerificationScript: "go test ./premise", DependsOn: []string{"T-US-058-002"}},
		} {
			next = plan()
			next.Stories[0].Tasks = []Task{tasks[0], tasks[1], other,
				{ID: "T-US-058-004", Mode: TaskModeAFK, DependsOn: []string{"T-US-058-005"}}}
			_, err := reviewing(review, next)
			if err == nil || !strings.Contains(err.Error(), "refinement removed task T-US-058-003 around a retained human boundary") {
				t.Fatalf("%s/%s: unrelated same-graph work accepted as replacement: %v", name, label, err)
			}
		}
	}
	// Reused ID: 003 stays in the graph under the same ID and the same edges,
	// but names unrelated work, as when Siivous reused an old ID after moving
	// the boundary. The original work is lost, so it is refused, even when
	// the title is kept; a task that still carries the description is a
	// legitimate edit.
	for name, tc := range map[string]struct {
		task   Task
		accept bool
	}{
		"unrelated work":         {Task{ID: "T-US-058-003", Title: "Rotate logs", Description: "Rotate the audit log", Mode: TaskModeAFK, VerificationScript: "go test ./premise", DependsOn: []string{"T-US-058-002"}}, false},
		"same title, other work": {Task{ID: "T-US-058-003", Title: "Record premise", Description: "Rotate the audit log", Mode: TaskModeAFK, VerificationScript: "go test ./premise", DependsOn: []string{"T-US-058-002"}}, false},
		"extended":               {Task{ID: "T-US-058-003", Title: "Other title", Description: "Record the premise in the Console, then link it", Mode: TaskModeAFK, VerificationScript: "go test ./premise", DependsOn: []string{"T-US-058-002"}}, true},
	} {
		next = plan()
		next.Stories[0].Tasks = []Task{tasks[0], tasks[1], tc.task, tasks[3]}
		for _, review := range []*PlanReview{{Assessment: "silent"}, {Assessment: "T-US-058-003 is wrong", KeyIssues: json.RawMessage(`["remove T-US-058-003"]`)}} {
			_, err := reviewing(review, next)
			if tc.accept && err != nil {
				t.Fatalf("%s: legitimate edit refused: %v", name, err)
			}
			if !tc.accept && (err == nil || !strings.Contains(err.Error(), "refinement removed task T-US-058-003 around a retained human boundary")) {
				t.Fatalf("%s: unrelated work under the reused ID accepted: %v", name, err)
			}
		}
	}
	// Missing predecessor: 003 waits on the answer and on 005. The refinement
	// removes both and adds 006 that waits only on the answer, so 006 does not
	// cover 003's predecessors and the drop stays refused.
	wide := plan()
	wide.Stories[0].Tasks = []Task{tasks[0], tasks[1],
		{ID: "T-US-058-005", Mode: TaskModeAFK, DependsOn: []string{"T-US-058-001"}},
		{ID: "T-US-058-003", Mode: TaskModeAFK, Description: "Record the premise in the Console", VerificationScript: "go test ./premise", DependsOn: []string{"T-US-058-002", "T-US-058-005"}},
		tasks[3]}
	next = plan()
	next.Stories[0].Tasks = []Task{tasks[0], tasks[1],
		{ID: "T-US-058-006", Mode: TaskModeAFK, Description: "Record the premise in the Console", VerificationScript: "go test ./premise", DependsOn: []string{"T-US-058-002"}},
		{ID: "T-US-058-004", Mode: TaskModeAFK, DependsOn: []string{"T-US-058-006"}}}
	rawWide, _ := json.Marshal(next)
	if got, err := New(&mockProvider{response: string(rawWide)}).RefinePlan(context.Background(), "intent", wide, &PlanReview{Assessment: "merge"}); err == nil {
		t.Fatalf("replacement missing a predecessor accepted: %+v", got)
	}
	// The HITL task itself is never removable.
	next = plan()
	next.Stories[0].Tasks = []Task{tasks[0], {ID: "T-US-058-004", Mode: TaskModeAFK, DependsOn: []string{"T-US-058-001"}}}
	if got, err := refine(next); err == nil {
		t.Fatalf("HITL task removed: %+v", got)
	}
}

func TestRequirementIdentityRuleSharedAcrossPlannerPrompts(t *testing.T) {
	// Without it the planner invents REQ aliases for the intent's condition
	// ids and the reviewer rejects every refinement for a mapping the story
	// format cannot carry.
	for name, prompt := range map[string]string{"generation": StoryGenerationPrompt, "review": StoryReviewPrompt, "fix": StoryFixPrompt} {
		if !strings.Contains(prompt, RequirementIdentityRule) {
			t.Fatalf("%s prompt lacks the requirement identity rule", name)
		}
	}
	if strings.Contains(StoryReviewPrompt, "Each REQ-XXX in the intent") {
		t.Fatal("review still requires REQ-XXX identifiers the intent may not use")
	}
}

func TestRepositoryScopeRuleSharedAcrossPlannerPrompts(t *testing.T) {
	// Without it a single-repository Goal is planned a task in another
	// repository, which no stage in this candidate can do or verify.
	for name, prompt := range map[string]string{"generation": StoryGenerationPrompt, "compact": CompactStoryGenerationPrompt, "review": StoryReviewPrompt, "fix": StoryFixPrompt} {
		if !strings.Contains(prompt, RepositoryScopeRule) {
			t.Fatalf("%s prompt lacks the repository scope rule", name)
		}
	}
}

func TestDeliveryEvidenceRuleSharedAcrossPlannerPrompts(t *testing.T) {
	// Without it the planner makes tasks finish on evidence only the
	// delivered, running candidate can produce, and review refuses every
	// fresh plan (openexec f5cae74f, run ff3c0c5e).
	for name, prompt := range map[string]string{"generation": StoryGenerationPrompt, "compact": CompactStoryGenerationPrompt, "review": StoryReviewPrompt, "fix": StoryFixPrompt} {
		if !strings.Contains(prompt, DeliveryEvidenceRule) {
			t.Fatalf("%s prompt lacks the delivery-ordered evidence rule", name)
		}
	}
	for _, want := range []string{"never a task's acceptance criterion", "Goal review after delivery", "Do not reject a plan for leaving"} {
		if !strings.Contains(DeliveryEvidenceRule, want) {
			t.Fatalf("delivery evidence rule lost %q", want)
		}
	}
}

// An automatic neighbour of a retained boundary that refinement folded into
// another task (sig-dcc1cf6ed35e, "refinement removed task T-US-058-003 around
// a retained human boundary"). The recorded plans were not retrievable, so this
// fixture is synthetic.
func TestHumanBoundaryRefinementMayFoldAutomaticNeighbour(t *testing.T) {
	const reason = "Owner accepts the cleaning schedule"
	original := func() *ProjectPlan {
		return &ProjectPlan{Stories: []Story{{ID: "US-058", Title: "S", Tasks: []Task{
			{ID: "T-US-058-001", Mode: TaskModeAFK},
			{ID: "T-US-058-002", Mode: TaskModeAFK, DependsOn: []string{"T-US-058-001"}},
			{ID: "T-US-058-003", Mode: TaskModeAFK, DependsOn: []string{"T-US-058-002"}},
			{ID: "T-US-058-004", Mode: TaskModeHITL, DecisionReason: reason, DependsOn: []string{"T-US-058-003"}},
			{ID: "T-US-058-005", Mode: TaskModeAFK, DependsOn: []string{"T-US-058-004"}},
		}}}}
	}
	refine := func(next *ProjectPlan) (*ProjectPlan, error) {
		raw, _ := json.Marshal(next)
		return New(&mockProvider{response: string(raw)}).RefinePlan(context.Background(), "intent", original(), &PlanReview{Assessment: "merge 002 and 003"})
	}
	noDangling := func(t *testing.T, p *ProjectPlan) {
		t.Helper()
		ids := map[string]bool{}
		for _, s := range p.Stories {
			for _, tk := range s.Tasks {
				ids[tk.ID] = true
			}
		}
		for _, s := range p.Stories {
			for _, tk := range s.Tasks {
				for _, d := range tk.DependsOn {
					if !ids[d] {
						t.Fatalf("%s depends on missing %s", tk.ID, d)
					}
					if d == tk.ID {
						t.Fatalf("%s depends on itself", tk.ID)
					}
				}
			}
		}
	}
	dropThird := func(p *ProjectPlan) {
		p.Stories[0].Tasks = append(p.Stories[0].Tasks[:2], p.Stories[0].Tasks[3:]...)
	}

	t.Run("folded into its dependency, named", func(t *testing.T) {
		p := original()
		p.Stories[0].Tasks[1].Description = "Also does what T-US-058-003 did"
		dropThird(p)
		p.Stories[0].Tasks[2].DependsOn = []string{"T-US-058-002"}
		got, err := refine(p)
		if err != nil {
			t.Fatalf("refused: %v", err)
		}
		if err := got.Validate(); err != nil {
			t.Fatal(err)
		}
		noDangling(t, got)
		if h := got.Stories[0].Tasks[2]; h.Mode != TaskModeHITL || h.DecisionReason != reason || !reflect.DeepEqual(h.DependsOn, []string{"T-US-058-002"}) {
			t.Fatalf("boundary not kept pointing at the absorber: %+v", h)
		}
	})

	t.Run("dangling edge to the folded task is re-pointed", func(t *testing.T) {
		p := original()
		o := p.Stories[0].Tasks
		p.Stories[0].Tasks = []Task{
			o[0],
			{ID: "T-US-058-002", Mode: TaskModeAFK, DependsOn: []string{"T-US-058-001"}, Description: "includes T-US-058-003"},
			{ID: "T-US-058-006", Mode: TaskModeAFK, DependsOn: []string{"T-US-058-003"}},
			{ID: "T-US-058-004", Mode: TaskModeHITL, DecisionReason: reason, DependsOn: []string{"T-US-058-002"}},
			o[4],
		}
		got, err := refine(p)
		if err != nil {
			t.Fatalf("refused: %v", err)
		}
		noDangling(t, got)
		if d := got.Stories[0].Tasks[2].DependsOn; !reflect.DeepEqual(d, []string{"T-US-058-002"}) {
			t.Fatalf("edge not re-pointed: %v", d)
		}
	})

	t.Run("folded into its dependent by edges", func(t *testing.T) {
		// 003 merged into the task that waited on it, which inherits its edge.
		o := original().Stories[0].Tasks
		orig := &ProjectPlan{Stories: []Story{{ID: "US-058", Title: "S", Tasks: []Task{
			o[0], o[1], o[2],
			{ID: "T-US-058-006", Mode: TaskModeAFK, DependsOn: []string{"T-US-058-003"}},
			{ID: "T-US-058-004", Mode: TaskModeHITL, DecisionReason: reason, DependsOn: []string{"T-US-058-003", "T-US-058-006"}},
		}}}}
		next := &ProjectPlan{Stories: []Story{{ID: "US-058", Title: "S", Tasks: []Task{
			o[0], o[1],
			{ID: "T-US-058-006", Mode: TaskModeAFK, DependsOn: []string{"T-US-058-002"}},
			{ID: "T-US-058-004", Mode: TaskModeHITL, DecisionReason: reason, DependsOn: []string{"T-US-058-006"}},
		}}}}
		raw, _ := json.Marshal(next)
		got, err := New(&mockProvider{response: string(raw)}).RefinePlan(context.Background(), "intent", orig, &PlanReview{Assessment: "merge"})
		if err != nil {
			t.Fatalf("refused: %v", err)
		}
		noDangling(t, got)
		if d := got.Stories[0].Tasks[3].DependsOn; !reflect.DeepEqual(d, []string{"T-US-058-006"}) {
			t.Fatalf("boundary edges: %v", d)
		}
	})

	// Near misses: still refused.
	t.Run("plain drop of the neighbour is accepted and its edges removed", func(t *testing.T) {
		p := original()
		dropThird(p)
		got, err := refine(p)
		if err != nil {
			t.Fatalf("refused: %v", err)
		}
		if err := got.Validate(); err != nil {
			t.Fatal(err)
		}
		noDangling(t, got)
		if h := got.Stories[0].Tasks[2]; h.Mode != TaskModeHITL || h.DecisionReason != reason || len(h.DependsOn) != 0 {
			t.Fatalf("boundary after drop: %+v", h)
		}
	})
	t.Run("a fold never leaves a task depending on itself", func(t *testing.T) {
		p := original()
		p.Stories[0].Tasks[1].Description = "Also does what T-US-058-003 did"
		dropThird(p)
		got, err := refine(p)
		if err != nil {
			t.Fatalf("refused: %v", err)
		}
		noDangling(t, got)
		for _, tk := range got.Stories[0].Tasks {
			if slices.Contains(tk.DependsOn, tk.ID) {
				t.Fatalf("%s depends on itself: %v", tk.ID, tk.DependsOn)
			}
		}
	})
	t.Run("dropping the neighbour while keeping an unrelated task is accepted only for automatic work", func(t *testing.T) {
		p := original()
		p.Stories[0].Tasks[3].Mode = TaskModeAFK // human task weakened is restored, not a drop
		dropThird(p)
		got, err := refine(p)
		if err != nil {
			t.Fatalf("refused: %v", err)
		}
		if got.Stories[0].Tasks[2].Mode != TaskModeHITL {
			t.Fatalf("human boundary lost: %+v", got.Stories[0].Tasks[2])
		}
	})
	t.Run("folding the human task is refused", func(t *testing.T) {
		p := original()
		p.Stories[0].Tasks[2].Description = "absorbs T-US-058-004"
		p.Stories[0].Tasks = append(p.Stories[0].Tasks[:3], p.Stories[0].Tasks[4:]...)
		if _, err := refine(p); err == nil || !strings.Contains(err.Error(), "refinement removed task T-US-058-004") {
			t.Fatalf("want removal refusal, got %v", err)
		}
	})
	t.Run("dropping the neighbour while the boundary moves stories is refused", func(t *testing.T) {
		p := original()
		h := p.Stories[0].Tasks[3]
		h.DependsOn = nil
		dropThird(p)
		p.Stories[0].Tasks = p.Stories[0].Tasks[:2]
		p.Stories = append(p.Stories, Story{ID: "US-059", Title: "Human", DependsOn: []string{"US-058"}, Tasks: []Task{h}})
		if _, err := refine(p); err == nil || !strings.Contains(err.Error(), "refinement removed task T-US-058-003") {
			t.Fatalf("want removal refusal, got %v", err)
		}
	})
}

// The human boundary sits in another story than the dropped neighbour.
func TestHumanBoundaryRefinementMayDropNeighbourAcrossStories(t *testing.T) {
	const reason = "Owner accepts the schedule"
	original := func() *ProjectPlan {
		return &ProjectPlan{Stories: []Story{
			{ID: "US-058", Title: "A", Tasks: []Task{
				{ID: "T-US-058-001", Mode: TaskModeAFK},
				{ID: "T-US-058-002", Mode: TaskModeAFK, DependsOn: []string{"T-US-058-001"}},
			}},
			{ID: "US-059", Title: "B", DependsOn: []string{"US-058"}, Tasks: []Task{
				{ID: "T-US-059-001", Mode: TaskModeHITL, DecisionReason: reason, DependsOn: []string{"T-US-058-002"}},
				{ID: "T-US-059-002", Mode: TaskModeAFK, DependsOn: []string{"T-US-059-001"}},
			}},
		}}
	}
	refine := func(next *ProjectPlan) (*ProjectPlan, error) {
		raw, _ := json.Marshal(next)
		return New(&mockProvider{response: string(raw)}).RefinePlan(context.Background(), "intent", original(), &PlanReview{Assessment: "drop"})
	}
	check := func(t *testing.T, p *ProjectPlan) {
		t.Helper()
		ids := map[string]bool{}
		for _, s := range p.Stories {
			for _, tk := range s.Tasks {
				ids[tk.ID] = true
			}
		}
		for _, s := range p.Stories {
			for _, tk := range s.Tasks {
				for _, d := range tk.DependsOn {
					if !ids[d] || d == tk.ID {
						t.Fatalf("%s has bad dependency %s", tk.ID, d)
					}
				}
			}
		}
	}
	t.Run("automatic task before the boundary is dropped", func(t *testing.T) {
		p := original()
		p.Stories[0].Tasks = p.Stories[0].Tasks[:1]
		p.Stories[1].Tasks[0].DependsOn = nil
		got, err := refine(p)
		if err != nil {
			t.Fatalf("refused: %v", err)
		}
		check(t, got)
		if h := got.Stories[1].Tasks[0]; h.Mode != TaskModeHITL || h.DecisionReason != reason {
			t.Fatalf("boundary lost: %+v", h)
		}
	})
	// Work waiting on the owner's answer is not a plain drop: nothing replaces
	// it, so it is refused even from another story, and even when a survivor
	// merely names its id.
	for name, note := range map[string]string{"dropped": "", "only named by a survivor": "see T-US-058-003", "copied into a survivor without its check": "Record the answer, was T-US-058-003"} {
		t.Run("dependent of the boundary in another story is refused when "+name, func(t *testing.T) {
			o := original()
			o.Stories[0].Tasks = append(o.Stories[0].Tasks, Task{ID: "T-US-058-003", Title: "Record", Description: "Record the answer", Mode: TaskModeAFK, VerificationScript: "go test ./record", DependsOn: []string{"T-US-059-001"}})
			next := original()
			next.Stories[0].Tasks[1].Description = note
			b, _ := json.Marshal(next)
			got, err := New(&mockProvider{response: string(b)}).RefinePlan(context.Background(), "intent", o, &PlanReview{Assessment: "drop"})
			if err == nil || !strings.Contains(err.Error(), "refinement removed task T-US-058-003 around a retained human boundary") {
				t.Fatalf("want removal refusal, got %+v, %v", got, err)
			}
		})
	}
	t.Run("boundary moved to a third story is still refused", func(t *testing.T) {
		p := original()
		h := p.Stories[1].Tasks[0]
		h.DependsOn = nil
		p.Stories[0].Tasks = p.Stories[0].Tasks[:1]
		p.Stories[1].Tasks = p.Stories[1].Tasks[1:]
		p.Stories[1].Tasks[0].DependsOn = nil
		p.Stories = append(p.Stories, Story{ID: "US-060", Title: "C", Tasks: []Task{h}})
		if _, err := refine(p); err == nil || !strings.Contains(err.Error(), "refinement removed task T-US-058-002") && !strings.Contains(err.Error(), "T-US-059-001") {
			t.Fatalf("want refusal, got %v", err)
		}
	})
	t.Run("boundary whose story is gone is still refused", func(t *testing.T) {
		p := original()
		p.Stories = p.Stories[:1]
		p.Stories[0].Tasks = p.Stories[0].Tasks[:1]
		if _, err := refine(p); err == nil {
			t.Fatal("want refusal")
		}
	})
}

// A dependent with a title but no description has no work content to compare.
// Keeping its ID and title while a description naming other work appears is
// unrelated work under a reused ID, and stays refused; an untouched one stays.
func TestHumanBoundaryReusedIDOfUndescribedDependentIsRefused(t *testing.T) {
	plan := func(desc string) *ProjectPlan {
		return &ProjectPlan{Stories: []Story{{ID: "US-058", Title: "Terminus", Tasks: []Task{
			{ID: "T-US-058-001", Mode: TaskModeAFK},
			{ID: "T-US-058-002", Mode: TaskModeHITL, DecisionReason: "Owner grants access", Description: "Grant access", DependsOn: []string{"T-US-058-001"}},
			{ID: "T-US-058-003", Title: "Record premise", Description: desc, Mode: TaskModeAFK, DependsOn: []string{"T-US-058-002"}},
		}}}}
	}
	for name, tc := range map[string]struct {
		desc   string
		accept bool
	}{
		"other work under kept title": {"Rotate the audit log", false},
		"unchanged":                   {"", true},
	} {
		for _, review := range []*PlanReview{{Assessment: "silent"}, {Assessment: "T-US-058-003 is wrong", KeyIssues: json.RawMessage(`["remove T-US-058-003"]`)}} {
			raw, _ := json.Marshal(plan(tc.desc))
			_, err := New(&mockProvider{response: string(raw)}).RefinePlan(context.Background(), "intent", plan(""), review)
			if tc.accept && err != nil {
				t.Fatalf("%s: refused: %v", name, err)
			}
			if !tc.accept && (err == nil || !strings.Contains(err.Error(), "refinement removed task T-US-058-003 around a retained human boundary")) {
				t.Fatalf("%s: accepted: %v", name, err)
			}
		}
	}
}
