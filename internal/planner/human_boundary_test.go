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
	if got, err := New(&mockProvider{response: string(raw)}).RefinePlan(context.Background(), "intent", chain(), &PlanReview{Assessment: "drop integration"}); err == nil {
		t.Fatalf("refinement removed the boundary's direct dependency: %+v", got)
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

// A boundary whose ID went to automatic work is folded into a new task only
// when that task is the same decision. An unrelated or uncertain new question
// is no answer to the old one: the old question and the work waiting on it stay.
func TestHumanBoundaryReusedIDKeepsBoundaryUnlessSameDecision(t *testing.T) {
	const reason = "Owner must grant production access"
	draft := func() *ProjectPlan {
		return &ProjectPlan{Stories: []Story{{ID: "US-001", Title: "Deliver", Tasks: []Task{
			{ID: "T-US-001-001", Title: "Prepare", Mode: TaskModeAFK},
			{ID: "T-US-001-002", Title: "Grant access", Description: "Grant it", Mode: TaskModeHITL, DecisionReason: reason, DecisionRef: "decision:access", DependsOn: []string{"T-US-001-001"}},
			{ID: "T-US-001-003", Title: "Apply", Mode: TaskModeAFK, DependsOn: []string{"T-US-001-002"}},
		}}}}
	}
	// The boundary's ID goes to automatic work, its dependent loses the edge
	// and the refinement adds the given owner questions.
	reuse := func(asks ...Task) *ProjectPlan {
		p := draft()
		p.Stories[0].Tasks[1] = Task{ID: "T-US-001-002", Title: "Write the script", Mode: TaskModeAFK, DependsOn: []string{"T-US-001-001"}}
		p.Stories[0].Tasks[2].DependsOn = nil
		p.Stories[0].Tasks = append(p.Stories[0].Tasks, asks...)
		return p
	}
	ask := func(id, why, ref string) Task {
		return Task{ID: id, Title: "Ask " + id, Mode: TaskModeHITL, DecisionReason: why, DecisionRef: ref}
	}
	refine := func(original, next *ProjectPlan) (*ProjectPlan, error) {
		raw, _ := json.Marshal(next)
		return New(&mockProvider{response: string(raw)}).RefinePlan(context.Background(), "intent", original, &PlanReview{Assessment: "rework"})
	}
	// keeps asserts the original question survived under a fresh id and that
	// the dependent waits for it.
	keeps := func(t *testing.T, original, next *ProjectPlan) {
		t.Helper()
		got, err := refine(original, next)
		if err != nil {
			t.Fatal(err)
		}
		if err := got.Validate(); err != nil {
			t.Fatalf("refined plan invalid: %v", err)
		}
		want := original.Stories[0].Tasks[1]
		i := slices.IndexFunc(got.Stories[0].Tasks, func(c Task) bool { return c.Title == want.Title })
		if i < 0 {
			t.Fatalf("owner boundary dropped: %+v", got.Stories[0].Tasks)
		}
		want.ID = got.Stories[0].Tasks[i].ID
		if !reflect.DeepEqual(got.Stories[0].Tasks[i], want) {
			t.Fatalf("boundary changed: %+v", got.Stories[0].Tasks[i])
		}
		apply, _ := refinedTask(got, "T-US-001-003")
		if !reflect.DeepEqual(apply.DependsOn, []string{want.ID}) {
			t.Fatalf("dependent no longer waits for the owner: %v", apply.DependsOn)
		}
	}

	for name, asks := range map[string][]Task{
		"unrelated question":            {ask("T-US-001-004", "Owner must choose the retention period", "")},
		"reworded reason":               {ask("T-US-001-004", "Owner must grant the production access", "")},
		"same reason other reference":   {ask("T-US-001-004", reason, "decision:billing")},
		"two candidates for one reason": {ask("T-US-001-004", reason, ""), ask("T-US-001-005", reason, "")},
	} {
		t.Run(name, func(t *testing.T) { keeps(t, draft(), reuse(asks...)) })
	}

	// One question cannot stand in for two boundaries that share a reason.
	t.Run("two boundaries share the reason", func(t *testing.T) {
		other := Task{ID: "T-US-001-007", Title: "Grant again", Mode: TaskModeHITL, DecisionReason: reason}
		original, next := draft(), reuse(ask("T-US-001-004", reason, ""))
		original.Stories[0].Tasks = append(original.Stories[0].Tasks, other)
		next.Stories[0].Tasks = append(next.Stories[0].Tasks, other)
		keeps(t, original, next)
	})

	t.Run("same decision in a new untied story", func(t *testing.T) {
		next := reuse()
		next.Stories = append(next.Stories, Story{ID: "US-002", Title: "Ask", Tasks: []Task{ask("T-US-002-001", reason, "")}})
		got, err := refine(draft(), next)
		if err != nil {
			t.Fatal(err)
		}
		apply, _ := refinedTask(got, "T-US-001-003")
		if !reflect.DeepEqual(apply.DependsOn, []string{"T-US-002-001"}) {
			t.Fatalf("dependent not moved to the replacement: %v", apply.DependsOn)
		}
	})

	// The same rule where the boundary's id disappeared instead of being
	// reused: one question cannot absorb two boundaries, and a question about
	// another decision is not a renumbering.
	t.Run("removed boundaries are not folded together", func(t *testing.T) {
		original := draft()
		original.Stories[0].Tasks = append(original.Stories[0].Tasks, Task{ID: "T-US-001-007", Title: "Grant again", Mode: TaskModeHITL, DecisionReason: reason})
		next := draft()
		next.Stories[0].Tasks[1] = ask("T-US-001-004", reason, "")
		next.Stories[0].Tasks[2].DependsOn = []string{"T-US-001-004"}
		got, err := refine(original, next)
		if err == nil || !strings.Contains(err.Error(), "refinement removed task T-US-001-002") {
			t.Fatalf("want removal refusal, got %+v %v", got, err)
		}
	})

	t.Run("removed boundary is not another reference", func(t *testing.T) {
		next := draft()
		next.Stories[0].Tasks[1] = ask("T-US-001-004", reason, "decision:billing")
		next.Stories[0].Tasks[2].DependsOn = []string{"T-US-001-004"}
		got, err := refine(draft(), next)
		if err == nil || !strings.Contains(err.Error(), "refinement removed task T-US-001-002") {
			t.Fatalf("want removal refusal, got %+v %v", got, err)
		}
	})

	t.Run("dependent cannot be removed", func(t *testing.T) {
		next := reuse(ask("T-US-001-004", "Owner must choose the retention period", ""))
		next.Stories[0].Tasks = slices.Delete(next.Stories[0].Tasks, 2, 3)
		got, err := refine(draft(), next)
		if err == nil || !strings.Contains(err.Error(), "refinement removed task T-US-001-003") {
			t.Fatalf("want removal refusal, got %+v %v", got, err)
		}
	})

	t.Run("same decision under a new id", func(t *testing.T) {
		moved := ask("T-US-001-004", " "+reason+" ", "")
		moved.Description = "Reworded"
		got, err := refine(draft(), reuse(moved))
		if err != nil {
			t.Fatal(err)
		}
		if err := got.Validate(); err != nil {
			t.Fatalf("refined plan invalid: %v", err)
		}
		if len(got.Stories[0].Tasks) != 4 {
			t.Fatalf("owner asked twice: %+v", got.Stories[0].Tasks)
		}
		task, _ := refinedTask(got, "T-US-001-004")
		if task.DecisionRef != "decision:access" || task.Description != "Grant it" || !reflect.DeepEqual(task.DependsOn, []string{"T-US-001-001"}) {
			t.Fatalf("replacement does not carry the decision: %+v", *task)
		}
		apply, _ := refinedTask(got, "T-US-001-003")
		if !reflect.DeepEqual(apply.DependsOn, []string{"T-US-001-004"}) {
			t.Fatalf("dependent not moved to the replacement: %v", apply.DependsOn)
		}
	})
}

func TestHumanBoundaryRefinementDoesNotWriteTheBoundaryOntoReusedWork(t *testing.T) {
	// Lennot cf886109 on 12-12: the draft's T-US-083-001 was an owner step
	// ("Document the version route deployment and the owner's deploy"). Review
	// said it was mis-modeled; refinement split it into T-US-084-001 (agent
	// docs) and T-US-084-002 (owner deploys) and gave T-US-083-001 to the
	// D1.sh rewrite. The rewrite must stay agent work.
	draft := func() *ProjectPlan {
		return &ProjectPlan{Stories: []Story{
			{ID: "US-082", Title: "Route", Tasks: []Task{{ID: "T-US-082-001", Title: "Return the revision", Mode: TaskModeAFK}}},
			{ID: "US-083", Title: "Deploy", DependsOn: []string{"US-082"}, Tasks: []Task{
				{ID: "T-US-083-001", Title: "Document the deployment and the owner's deploy", Description: "Write docs/DEPLOY.md; the owner deploys.", Mode: TaskModeHITL, DecisionReason: "Deploying is an external effect only the owner can take."},
			}},
		}}
	}
	rewrite := Task{ID: "T-US-083-001", Title: "Rewrite D1.sh to read the served revision", Description: "Replace the text-token checks in D1.sh.", Mode: TaskModeAFK}
	refine := func(next *ProjectPlan) *ProjectPlan {
		t.Helper()
		raw, _ := json.Marshal(next)
		got, err := New(&mockProvider{response: string(raw)}).RefinePlan(context.Background(), "intent", draft(), &PlanReview{Assessment: "T-US-083-001 is mis-modeled"})
		if err != nil {
			t.Fatal(err)
		}
		if err := got.Validate(); err != nil {
			t.Fatalf("refined plan invalid: %v", err)
		}
		return got
	}
	find := func(p *ProjectPlan, id string) *Task {
		task, _ := refinedTask(p, id)
		return task
	}

	moved := draft()
	moved.Stories[1].Tasks = []Task{rewrite}
	moved.Stories = append(moved.Stories, Story{ID: "US-084", Title: "Hand over", DependsOn: []string{"US-083"}, Tasks: []Task{
		{ID: "T-US-084-001", Title: "Document the deployment", Mode: TaskModeAFK},
		{ID: "T-US-084-002", Title: "Owner deploys", Mode: TaskModeHITL, DecisionReason: "Deploying is an external effect that only the owner can take.", DependsOn: []string{"T-US-084-001"}},
	}})
	got := refine(moved)
	if task := find(got, "T-US-083-001"); !reflect.DeepEqual(*task, rewrite) {
		t.Fatalf("reused id became the draft's owner step: %+v", *task)
	}
	// The new question rewords the reason, so it is not established as the same
	// decision: the draft's question stays as well.
	if boundary := find(got, "T-US-083-002"); boundary == nil || boundary.DecisionReason != draft().Stories[1].Tasks[0].DecisionReason {
		t.Fatalf("owner step dropped for a reworded question: %+v", got.Stories[1].Tasks)
	}

	// Kuvalinkki T-US-016-001 and T-US-023-001: the id went to agent work and
	// nothing new asks the owner. The work keeps the id and the owner is still
	// asked what was planned, under a fresh id.
	kept := draft()
	kept.Stories[1].Tasks = []Task{rewrite}
	got = refine(kept)
	if task := find(got, "T-US-083-001"); !reflect.DeepEqual(*task, rewrite) {
		t.Fatalf("reused id became the draft's owner step: %+v", *task)
	}
	boundary := find(got, "T-US-083-002")
	if boundary == nil {
		t.Fatalf("owner step dropped: %+v", got.Stories[1].Tasks)
	}
	want := draft().Stories[1].Tasks[0]
	want.ID = "T-US-083-002"
	if !reflect.DeepEqual(*boundary, want) {
		t.Fatalf("owner step not kept as planned: %+v", *boundary)
	}
}
