package manager

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/openexec/openexec/internal/planner"
	"github.com/openexec/openexec/internal/release"
)

func TestHumanBoundaryImportPathsPreserveSchedulingAndMetadata(t *testing.T) {
	for _, path := range []string{"legacy", "reviewed", "replayed"} {
		t.Run(path, func(t *testing.T) {
			e := newSchedulerTestEnv(t)
			p := &planner.ProjectPlan{Goals: []planner.Goal{{ID: "G", Title: "Deliver"}}, Stories: []planner.Story{{ID: "S", GoalID: "G", Title: "Deliver", VerificationScript: "go test ./...", Tasks: []planner.Task{
				{ID: "prepare", Title: "Prepare", Mode: planner.TaskModeAFK},
				{ID: "decision", Title: "Grant access", Mode: planner.TaskModeHITL, DecisionReason: "Owner must grant access", DecisionRef: "request:access", DependsOn: []string{"prepare"}},
				{ID: "apply", Title: "Use access", Mode: planner.TaskModeAFK, DependsOn: []string{"decision"}},
				{ID: "independent", Title: "Run independent checks", Mode: planner.TaskModeAFK},
			}}}}
			raw, _ := json.Marshal(p)
			e.mgr.cfg.PlanGenerator = fixedPlanCompletion(string(raw))
			e.mgr.cfg.PlanReviewer = fixedPlanCompletion(replayReviewFixture)
			if err := os.WriteFile(filepath.Join(e.dir, "INTENT.md"), []byte("Deliver"), 0600); err != nil {
				t.Fatal(err)
			}
			req := PlanRequest{IntentFile: "INTENT.md", NoValidate: true, AutoImport: true, Review: path != "legacy"}
			if path == "replayed" {
				req.RequestID = "boundary-import"
			}
			ctx := context.Background()
			result, err := e.mgr.Plan(ctx, req)
			if err != nil || !result.Valid {
				t.Fatalf("plan import = %+v, %v", result, err)
			}
			if path == "replayed" {
				fresh := &Manager{cfg: e.mgr.cfg, state: e.mgr.state}
				if _, err := fresh.Plan(ctx, req); err != nil {
					t.Fatal(err)
				}
			}
			// Read the persisted ledger, not the generated planner response.
			backlog, err := e.mgr.GetInternalReleaseManager()
			if err != nil {
				t.Fatal(err)
			}
			task, err := backlog.TaskSnapshot(ctx, "decision")
			if err != nil {
				t.Fatal(err)
			}
			if task.ExecutionMode() != release.TaskModeHITL || task.Metadata["decision_reason"] != "Owner must grant access" || task.Metadata["decision_ref"] != "request:access" {
				t.Fatalf("boundary metadata lost: %+v", task)
			}
			ready, err := backlog.RunnableTasks(ctx, []string{"S"})
			if err != nil || len(ready) != 2 {
				t.Fatalf("eligible work: %+v, %v", ready, err)
			}
			for _, task := range ready {
				if task.ID != "prepare" && task.ID != "independent" {
					t.Fatalf("human boundary bypassed: %s", task.ID)
				}
			}
		})
	}
}

// A reviewed refinement may drop work that only waited on a human boundary when
// it replaces that work structurally (the terminus now waits behind the answer
// itself); the imported ledger keeps the boundary and the downstream work waits.
func TestHumanBoundaryRefinementDropRequestedByReviewImports(t *testing.T) {
	e := newSchedulerTestEnv(t)
	plan := func(tasks ...planner.Task) string {
		raw, _ := json.Marshal(&planner.ProjectPlan{Goals: []planner.Goal{{ID: "G", Title: "Deliver"}}, Stories: []planner.Story{{ID: "S", GoalID: "G", Title: "Deliver", VerificationScript: "go test ./...", Tasks: tasks}}})
		return string(raw)
	}
	prepare := planner.Task{ID: "prepare", Title: "Prepare", Mode: planner.TaskModeAFK}
	decision := planner.Task{ID: "decision", Title: "Grant access", Mode: planner.TaskModeHITL, DecisionReason: "Owner must grant access", DependsOn: []string{"prepare"}}
	generated := 0
	e.mgr.cfg.PlanGenerator = planCompletionFunc(func(_ context.Context, _ string) (string, error) {
		generated++
		if generated == 1 {
			return plan(prepare, decision,
				planner.Task{ID: "apply", Title: "Record premise", Description: "Record the premise in the Console", Mode: planner.TaskModeAFK, VerificationScript: "go test ./premise", DependsOn: []string{"decision"}},
				planner.Task{ID: "final", Title: "Terminus", Mode: planner.TaskModeAFK, DependsOn: []string{"apply"}}), nil
		}
		return plan(prepare, decision, planner.Task{ID: "final", Title: "Terminus", Description: "Terminus. Record the premise in the Console", Mode: planner.TaskModeAFK, VerificationScript: "go test ./premise", DependsOn: []string{"prepare", "decision"}}), nil
	})
	e.mgr.cfg.PlanReviewer = fixedPlanCompletion(`{"approved":false,"assessment":"Remove task apply: the terminus does not need that premise"}`)
	if err := os.WriteFile(filepath.Join(e.dir, "INTENT.md"), []byte("Deliver"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	result, err := e.mgr.Plan(ctx, PlanRequest{IntentFile: "INTENT.md", NoValidate: true, AutoImport: true, Review: true, RequestID: "drop-requested"})
	if err != nil || !result.Valid || generated != 2 {
		t.Fatalf("plan = %+v, %v (generations %d)", result, err, generated)
	}
	backlog, err := e.mgr.GetInternalReleaseManager()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := backlog.TaskSnapshot(ctx, "decision"); err != nil {
		t.Fatalf("HITL task not imported: %v", err)
	}
	if _, err := backlog.TaskSnapshot(ctx, "apply"); err == nil {
		t.Fatal("dropped task imported")
	}
	ready, err := backlog.RunnableTasks(ctx, []string{"S"})
	if err != nil || len(ready) != 1 || ready[0].ID != "prepare" {
		t.Fatalf("terminus must wait for the owner's answer: %+v, %v", ready, err)
	}
}
