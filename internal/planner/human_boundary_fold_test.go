package planner

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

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
	t.Run("plain drop of the neighbour is refused", func(t *testing.T) {
		p := original()
		dropThird(p)
		p.Stories[0].Tasks[2].DependsOn = []string{"T-US-058-002"}
		if _, err := refine(p); err == nil || !strings.Contains(err.Error(), "refinement removed task T-US-058-003") {
			t.Fatalf("want removal refusal, got %v", err)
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
	t.Run("a human task naming the neighbour is not an absorber", func(t *testing.T) {
		p := original()
		p.Stories[0].Tasks[3].Description = "mentions T-US-058-003"
		dropThird(p)
		p.Stories[0].Tasks[2].DependsOn = []string{"T-US-058-002"}
		if _, err := refine(p); err == nil || !strings.Contains(err.Error(), "refinement removed task T-US-058-003") {
			t.Fatalf("want removal refusal, got %v", err)
		}
	})
}
