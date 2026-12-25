package manager

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/openexec/openexec/internal/planner"
)

// The failing Siivous shape with the work lost by accident: the refinement
// drops the dependent of the human boundary and the terminus is merely detached
// from it, so nothing replaces the work. The plan structure decides: refused,
// nothing imported.
func TestReviewedPlanRefinementDroppingBoundaryDependentByAccidentIsRefused(t *testing.T) {
	e := newSchedulerTestEnv(t)
	plan := func(tasks ...planner.Task) string {
		raw, _ := json.Marshal(&planner.ProjectPlan{Goals: []planner.Goal{{ID: "G", Title: "Deliver"}}, Stories: []planner.Story{{ID: "S", GoalID: "G", Title: "Deliver", VerificationScript: "go test ./...", Tasks: tasks}}})
		return string(raw)
	}
	prepare := planner.Task{ID: "prepare", Title: "Prepare", Mode: planner.TaskModeAFK}
	decision := planner.Task{ID: "decision", Title: "Grant access", Mode: planner.TaskModeHITL, DecisionReason: "Owner must grant access", DependsOn: []string{"prepare"}}
	generated := 0
	e.mgr.cfg.PlanGenerator = planCompletionFunc(func(context.Context, string) (string, error) {
		generated++
		if generated == 1 {
			return plan(prepare, decision,
				planner.Task{ID: "apply", Title: "Record premise", Mode: planner.TaskModeAFK, DependsOn: []string{"decision"}},
				planner.Task{ID: "final", Title: "Terminus", Mode: planner.TaskModeAFK, DependsOn: []string{"apply"}}), nil
		}
		return plan(prepare, decision, planner.Task{ID: "final", Title: "Terminus", Mode: planner.TaskModeAFK, DependsOn: []string{"prepare"}}), nil
	})
	e.mgr.cfg.PlanReviewer = fixedPlanCompletion(`{"approved":false,"assessment":"Task apply touches files out of order"}`)
	if err := os.WriteFile(filepath.Join(e.dir, "INTENT.md"), []byte("Deliver"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	result, err := e.mgr.Plan(ctx, PlanRequest{IntentFile: "INTENT.md", NoValidate: true, AutoImport: true, Review: true, RequestID: "accidental-drop"})
	if err == nil && result.Valid {
		t.Fatalf("accidental drop accepted: %+v", result)
	}
	if err != nil && !strings.Contains(err.Error(), "refinement removed task apply around a retained human boundary") {
		t.Fatalf("refused for another reason: %v", err)
	}
	if backlog, berr := e.mgr.GetInternalReleaseManager(); berr == nil {
		if _, serr := backlog.TaskSnapshot(ctx, "decision"); serr == nil {
			t.Fatal("refused refinement was imported")
		}
	}
}

// The Siivous shape with the dropped dependent's work moved: the refinement
// removes "apply" and a surviving task waits on the answer exactly as it did.
// Only the one that carries apply's own work (its verification script) is a
// replacement; unrelated work in the same graph is refused. A fixture replay,
// not a real continuation.
func TestReviewedPlanRefinementReplacingBoundaryDependentNeedsTheSameWork(t *testing.T) {
	for _, tc := range []struct {
		name, script, desc, id, title string
		accepted                      bool
	}{
		{"same work", "go test ./premise", "Record the premise in the Console", "record", "Record", true},
		{"unrelated work, same graph", "go test ./premise", "Rotate the audit log", "record", "Record", false},
		{"unrelated work under the reused ID", "go test ./premise", "Rotate the audit log", "apply", "Record", false},
		{"reused ID and title, other work", "go test ./premise", "Rotate the audit log", "apply", "Record premise", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newSchedulerTestEnv(t)
			plan := func(tasks ...planner.Task) string {
				raw, _ := json.Marshal(&planner.ProjectPlan{Goals: []planner.Goal{{ID: "G", Title: "Deliver"}}, Stories: []planner.Story{{ID: "S", GoalID: "G", Title: "Deliver", VerificationScript: "go test ./...", Tasks: tasks}}})
				return string(raw)
			}
			prepare := planner.Task{ID: "prepare", Title: "Prepare", Mode: planner.TaskModeAFK}
			decision := planner.Task{ID: "decision", Title: "Grant access", Mode: planner.TaskModeHITL, DecisionReason: "Owner must grant access", DependsOn: []string{"prepare"}}
			generated := 0
			e.mgr.cfg.PlanGenerator = planCompletionFunc(func(context.Context, string) (string, error) {
				generated++
				if generated == 1 {
					return plan(prepare, decision,
						planner.Task{ID: "apply", Title: "Record premise", Description: "Record the premise in the Console", Mode: planner.TaskModeAFK, VerificationScript: "go test ./premise", DependsOn: []string{"decision"}},
						planner.Task{ID: "final", Title: "Terminus", Mode: planner.TaskModeAFK, DependsOn: []string{"apply"}}), nil
				}
				return plan(prepare, decision,
					planner.Task{ID: tc.id, Title: tc.title, Description: tc.desc, Mode: planner.TaskModeAFK, VerificationScript: tc.script, DependsOn: []string{"decision"}},
					planner.Task{ID: "final", Title: "Terminus", Mode: planner.TaskModeAFK, DependsOn: []string{tc.id}}), nil
			})
			e.mgr.cfg.PlanReviewer = fixedPlanCompletion(`{"approved":false,"assessment":"Task apply touches files out of order"}`)
			if err := os.WriteFile(filepath.Join(e.dir, "INTENT.md"), []byte("Deliver"), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := e.mgr.Plan(context.Background(), PlanRequest{IntentFile: "INTENT.md", NoValidate: true, AutoImport: true, Review: true, RequestID: "replace-" + tc.name})
			refused := err != nil && strings.Contains(err.Error(), "refinement removed task apply around a retained human boundary")
			if tc.accepted && refused {
				t.Fatalf("replacement carrying the same work refused: %v", err)
			}
			if !tc.accepted && !refused {
				t.Fatalf("unrelated same-graph work accepted: %v", err)
			}
		})
	}
}

// The failing Siivous shape replayed through Manager.Plan from the retained
// excerpts (testdata, events 39, 41 and 46). Not a replay of the full run: the
// goal, baseline and story fields around the tasks are scaffolding.
//
// The refinement moved the HITL task and the D1 reader to US-064, reused
// T-US-058-001 and -002 for unrelated work, and left out T-US-058-003, the
// dependent of the HITL task. The two cases that give that ID back to a task
// are derived from the excerpts, not observed in the run.
func TestReviewedPlanRefinementReplaysSiivousExcerpts(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "siivous-e2a30043-excerpts.json"))
	if err != nil {
		t.Fatal(err)
	}
	type excerpt struct {
		Story string `json:"story"`
		planner.Task
	}
	var fixture struct {
		Original []excerpt `json:"original_tasks"`
		Review   string    `json:"review_assessment"`
		Refined  []excerpt `json:"refined_tasks"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	encode := func(tasks []excerpt) string {
		// The baseline and roles only let a two-story refinement pass the
		// outcome shape lint; the boundary check runs before it.
		p := &planner.ProjectPlan{
			Goals:    []planner.Goal{{ID: "G-001", Title: "Deliver"}},
			Baseline: &planner.Baseline{Approach: "none", Result: "none", Bar: "checks pass", Verdict: planner.VerdictBuild, Source: "fixture"},
		}
		for _, e := range tasks {
			if n := len(p.Stories); n == 0 || p.Stories[n-1].ID != e.Story {
				role := planner.RoleCore
				if n == 0 {
					role = planner.RoleSkeleton
				}
				p.Stories = append(p.Stories, planner.Story{ID: e.Story, GoalID: "G-001", Title: "Story " + e.Story, VerificationScript: "make observe-fixtures", Role: role, RealExample: "docs/deployment"})
			}
			s := &p.Stories[len(p.Stories)-1]
			s.Tasks = append(s.Tasks, e.Task)
		}
		out, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	review, err := json.Marshal(map[string]any{"approved": false, "assessment": fixture.Review})
	if err != nil {
		t.Fatal(err)
	}
	wire, diagrams := fixture.Original[2], fixture.Refined[0]
	if wire.ID != "T-US-058-003" || diagrams.ID != "T-US-058-001" {
		t.Fatalf("fixture order changed: %s %s", wire.ID, diagrams.ID)
	}
	// The unrelated diagram work of event 46 under the dependent's ID, and the
	// dependent's own definition kept under it.
	unrelated := diagrams
	unrelated.ID, unrelated.DependsOn = wire.ID, wire.DependsOn
	withDependent := func(e excerpt) []excerpt {
		return append([]excerpt{fixture.Refined[0], fixture.Refined[1], e}, fixture.Refined[2:]...)
	}
	for _, tc := range []struct {
		name     string
		refined  []excerpt
		accepted bool
	}{
		{"as refined at event 46", fixture.Refined, false},
		{"unrelated work under the dependent's ID", withDependent(unrelated), false},
		{"same work under the dependent's ID", withDependent(wire), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newSchedulerTestEnv(t)
			generated := 0
			e.mgr.cfg.PlanGenerator = planCompletionFunc(func(_ context.Context, prompt string) (string, error) {
				generated++
				if generated == 1 {
					return encode(fixture.Original), nil
				}
				if !strings.Contains(prompt, "walking skeleton is not thin") {
					t.Fatal("refinement omitted the retained review")
				}
				return encode(tc.refined), nil
			})
			e.mgr.cfg.PlanReviewer = fixedPlanCompletion(string(review))
			if err := os.WriteFile(filepath.Join(e.dir, "INTENT.md"), []byte("Deliver"), 0600); err != nil {
				t.Fatal(err)
			}
			result, err := e.mgr.Plan(context.Background(), PlanRequest{IntentFile: "INTENT.md", NoValidate: true, AutoImport: true, Review: true, RequestID: "siivous-excerpts"})
			if generated != 2 {
				t.Fatalf("refinement not reached: %d generations, %v", generated, err)
			}
			var tasks int
			if err := e.mgr.state.GetDB().QueryRow(`SELECT COUNT(*) FROM tasks`).Scan(&tasks); err != nil {
				t.Fatal(err)
			}
			if !tc.accepted {
				if err == nil || !strings.Contains(err.Error(), "refinement removed task T-US-058-003 around a retained human boundary") {
					t.Fatalf("lost dependent not refused: %+v, %v", result, err)
				}
				if tasks != 0 {
					t.Fatalf("refused refinement imported %d tasks", tasks)
				}
				return
			}
			if err != nil || !result.Valid || tasks != len(tc.refined) {
				t.Fatalf("same work refused: %+v, %d tasks, %v", result, tasks, err)
			}
		})
	}
}

// Each correction the replay depends on, removed through a build overlay (the
// candidate file is never written), must turn its own case red.
func TestReviewedPlanSiivousReplayFailsWithoutTheCorrection(t *testing.T) {
	source, err := filepath.Abs("../../internal/planner/human_boundary.go")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, control := range []struct{ name, old, replacement, red string }{
		{"reused ID check", "if next != nil && t.Mode != TaskModeHITL &&", "if false && next != nil && t.Mode != TaskModeHITL &&", "unrelated_work_under_the_dependent's_ID"},
		{"replacement proof", "if dependent && !needed && replaced {", "if _ = replaced; dependent && !needed {", "as_refined_at_event_46"},
	} {
		t.Run(control.name, func(t *testing.T) {
			if strings.Count(string(raw), control.old) != 1 {
				t.Fatal("removal control no longer matches")
			}
			dir := t.TempDir()
			replacement, overlayPath := filepath.Join(dir, "human_boundary.go"), filepath.Join(dir, "overlay.json")
			if err := os.WriteFile(replacement, []byte(strings.Replace(string(raw), control.old, control.replacement, 1)), 0600); err != nil {
				t.Fatal(err)
			}
			overlay, err := json.Marshal(map[string]any{"Replace": map[string]string{source: replacement}})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(overlayPath, overlay, 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			output, err := exec.CommandContext(ctx, "go", "test", "-buildvcs=false", "-overlay", overlayPath, "-run", "^TestReviewedPlanRefinementReplaysSiivousExcerpts$", "-count=1", "-v", ".").CombinedOutput()
			var verdicts []string
			for _, line := range strings.Split(string(output), "\n") {
				if line = strings.TrimSpace(line); strings.HasPrefix(line, "--- ") {
					verdicts = append(verdicts, line)
				}
			}
			summary := strings.Join(verdicts, "\n")
			// Exactly the parent and the one guarded case fail, by assertion.
			if ctx.Err() != nil || err == nil || strings.Count(summary, "--- FAIL") != 2 ||
				!strings.Contains(summary, "--- FAIL: TestReviewedPlanRefinementReplaysSiivousExcerpts/"+control.red+" ") ||
				!strings.Contains(string(output), "lost dependent not refused") {
				t.Fatalf("removal was not detected: %v\n%s", err, output)
			}
			t.Logf("correction removed:\n%s", summary)
		})
	}
}

const rejectedReplayReview = `{"approved":false,"assessment":"Missing reload evidence","key_issues":["Verify persistence after reload"]}`

func TestReviewedPlanRefinesRejectedReviewAndImportsOnce(t *testing.T) {
	e := newSchedulerTestEnv(t)
	e.mgr.cfg.MaxReviewCycles = 2
	generated, reviewed := 0, 0
	refined := strings.Replace(replayPlanFixture, "Verify the running editing journey", "Verify the running editing journey and persistence after reload", 1)
	e.mgr.cfg.PlanGenerator = planCompletionFunc(func(_ context.Context, prompt string) (string, error) {
		generated++
		if generated == 1 {
			return replayPlanFixture, nil
		}
		if !strings.Contains(prompt, "Missing reload evidence") || !strings.Contains(prompt, "Verify persistence after reload") {
			t.Fatal("refinement omitted retained findings")
		}
		return refined, nil
	})
	e.mgr.cfg.PlanReviewer = planCompletionFunc(func(_ context.Context, prompt string) (string, error) {
		reviewed++
		if reviewed == 1 {
			return rejectedReplayReview, nil
		}
		if !strings.Contains(prompt, "persistence after reload") {
			t.Fatal("refined plan not independently reviewed")
		}
		return replayReviewFixture, nil
	})
	result, err := e.mgr.Plan(context.Background(), replayRequest())
	if err != nil {
		t.Fatal(err)
	}
	// One review, one fix: the refined plan is imported without a second review.
	if !result.Valid || generated != 2 || reviewed != 1 {
		t.Fatalf("did not close ordinary review loop: %+v %d/%d", result, generated, reviewed)
	}
	if _, err := e.mgr.Plan(context.Background(), replayRequest()); err != nil {
		t.Fatal(err)
	}
	if generated != 2 || reviewed != 1 {
		t.Fatal("completed refinement repeated")
	}
	var reviews, imports, tasks int
	db := e.mgr.state.GetDB()
	db.QueryRow(`SELECT COUNT(*) FROM run_steps WHERE agent='plan-review-history'`).Scan(&reviews)
	db.QueryRow(`SELECT COUNT(*) FROM run_steps WHERE agent='reviewed-plan-import'`).Scan(&imports)
	db.QueryRow(`SELECT COUNT(*) FROM tasks`).Scan(&tasks)
	if reviews != 2 || imports != 1 || tasks != 2 {
		t.Fatalf("history/import count %d/%d/%d", reviews, imports, tasks)
	}
}

func TestReviewedPlanRestartDoesNotRefundInterruptedRefinement(t *testing.T) {
	e := newSchedulerTestEnv(t)
	e.mgr.cfg.MaxReviewCycles = 2
	generated := 0
	e.mgr.cfg.PlanGenerator = planCompletionFunc(func(context.Context, string) (string, error) {
		generated++
		if generated == 1 {
			return replayPlanFixture, nil
		}
		return "", context.Canceled
	})
	e.mgr.cfg.PlanReviewer = fixedPlanCompletion(rejectedReplayReview)
	if _, err := e.mgr.Plan(context.Background(), replayRequest()); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected refinement interruption: %v", err)
	}
	fresh := &Manager{cfg: e.mgr.cfg, state: e.mgr.state}
	fresh.cfg.MaxReviewCycles = 100 // A changed process configuration cannot extend this request.
	refinements := 0
	fresh.cfg.PlanGenerator = planCompletionFunc(func(_ context.Context, prompt string) (string, error) {
		refinements++
		if !strings.Contains(prompt, "Missing reload evidence") {
			t.Fatal("restart regenerated rather than refined")
		}
		return strings.Replace(replayPlanFixture, "Verify the running editing journey", "Verify retained reload result", 1), nil
	})
	result, err := fresh.Plan(context.Background(), replayRequest())
	if err != nil {
		t.Fatal(err)
	}
	if result.Valid || refinements != 0 {
		t.Fatal("retained review bound lost")
	}
	if _, err := fresh.Plan(context.Background(), replayRequest()); err != nil {
		t.Fatal(err)
	}
	if refinements != 0 {
		t.Fatal("exhausted request refined again")
	}
	var tasks int
	fresh.state.GetDB().QueryRow(`SELECT COUNT(*) FROM tasks`).Scan(&tasks)
	if tasks != 0 {
		t.Fatal("rejected plan imported")
	}
}

func TestReviewedPlanRefinementAllocatesBeforeRereview(t *testing.T) {
	e := newSchedulerTestEnv(t)
	e.mgr.cfg.MaxReviewCycles = 2
	generated, reviews := 0, 0
	e.mgr.cfg.PlanGenerator = planCompletionFunc(func(context.Context, string) (string, error) {
		generated++
		if generated == 1 {
			return replayPlanFixture, nil
		}
		if _, err := e.mgr.state.GetDB().Exec(`INSERT INTO goals(id,title,description) VALUES('G-1','Edit','Different retained purpose')`); err != nil {
			t.Fatal(err)
		}
		return strings.Replace(replayPlanFixture, "Verify the running editing journey", "Verify reload evidence", 1), nil
	})
	e.mgr.cfg.PlanReviewer = planCompletionFunc(func(context.Context, string) (string, error) {
		reviews++
		if reviews == 1 {
			return rejectedReplayReview, nil
		}
		var stories int
		if err := e.mgr.state.GetDB().QueryRow(`SELECT COUNT(*) FROM stories`).Scan(&stories); err != nil || stories != 0 {
			t.Fatalf("preflight persisted work: %d %v", stories, err)
		}
		return replayReviewFixture, nil
	})
	result, err := e.mgr.Plan(context.Background(), replayRequest())
	if err != nil {
		t.Fatal(err)
	}
	// The goal persisted meanwhile is that goal: refinement carries it as
	// persisted, never under a new ID.
	if reviews != 1 || result.Plan.Goals[0].ID != "G-1" || result.Plan.Goals[0].Description != "Different retained purpose" || result.Plan.Stories[0].GoalID != "G-1" {
		t.Fatalf("refinement not allocated consistently: %+v", result)
	}
	var description string
	if err := e.mgr.state.GetDB().QueryRow(`SELECT description FROM goals WHERE id='G-1'`).Scan(&description); err != nil || description != "Different retained purpose" {
		t.Fatalf("retained goal changed: %q %v", description, err)
	}
}

// The production failure of 2026-09-19: the fix prompt asks for stories only,
// the model answers with a bare array whose stories still cite the original
// goal, and the reviewed import died with "FOREIGN KEY constraint failed (787)".
func TestReviewedPlanRefinementKeepsCitedGoalsFromABareStoryArray(t *testing.T) {
	e := newSchedulerTestEnv(t)
	e.mgr.cfg.MaxReviewCycles = 2
	generated, reviewed := 0, 0
	refined := `[{"id":"US-001","title":"Edit","goal_id":"G-1","verification_script":"go test ./...","tasks":[{"id":"T-US-001-001","title":"Implement edit","description":"Implement and verify editing","mode":"afk"},{"id":"T-US-001-002","title":"Verify edit","description":"Verify the running editing journey and persistence after reload","mode":"afk","depends_on":["T-US-001-001"]}]}]`
	e.mgr.cfg.PlanGenerator = planCompletionFunc(func(_ context.Context, _ string) (string, error) {
		generated++
		if generated == 1 {
			return replayPlanFixture, nil
		}
		return refined, nil
	})
	e.mgr.cfg.PlanReviewer = planCompletionFunc(func(_ context.Context, _ string) (string, error) {
		reviewed++
		if reviewed == 1 {
			return rejectedReplayReview, nil
		}
		return replayReviewFixture, nil
	})
	result, err := e.mgr.Plan(context.Background(), replayRequest())
	if err != nil {
		t.Fatalf("refined plan import failed: %v", err)
	}
	if !result.Valid || generated != 2 || reviewed != 1 || len(result.Plan.Goals) != 1 || result.Plan.Goals[0].ID != "G-1" {
		t.Fatalf("refined plan lost its goal: %+v %d/%d", result.Plan.Goals, generated, reviewed)
	}
	var goals, stories int
	db := e.mgr.state.GetDB()
	db.QueryRow(`SELECT COUNT(*) FROM goals WHERE id='G-1'`).Scan(&goals)
	db.QueryRow(`SELECT COUNT(*) FROM stories WHERE goal_id='G-1'`).Scan(&stories)
	if goals != 1 || stories != 1 {
		t.Fatalf("goal/story persisted %d/%d", goals, stories)
	}
}

func TestReviewedPlanImportNamesADanglingGoalReference(t *testing.T) {
	e := newSchedulerTestEnv(t)
	e.mgr.cfg.MaxReviewCycles = 1
	e.mgr.cfg.PlanGenerator = planCompletionFunc(func(_ context.Context, _ string) (string, error) {
		return `{"goals":[{"id":"G-1","title":"Edit"}],"stories":[{"id":"US-1","title":"Edit","goal_id":"G-404","verification_script":"go test ./...","tasks":[{"id":"T-1","title":"Implement edit","description":"Implement","mode":"afk"}]}]}`, nil
	})
	e.mgr.cfg.PlanReviewer = planCompletionFunc(func(_ context.Context, _ string) (string, error) { return replayReviewFixture, nil })
	_, err := e.mgr.Plan(context.Background(), replayRequest())
	if err == nil || !strings.Contains(err.Error(), "US-1 references goal G-404") || strings.Contains(err.Error(), "787") {
		t.Fatalf("dangling goal not named: %v", err)
	}
}

// A refusal replayed after the planner changed is the same refusal forever:
// Agent Console Goal b5b5611a got three "fresh plans" in three seconds after
// the planner fix it waited for went live. A refused receipt from another
// build is planned again; an approved one, and one from this build, replay.
func TestReviewedPlanRefusalIsReplannedByAChangedPlanner(t *testing.T) {
	build := "old"
	defer func(previous func() string) { plannerBuild = previous }(plannerBuild)
	plannerBuild = func() string { return build }
	e := newSchedulerTestEnv(t)
	e.mgr.cfg.MaxReviewCycles = 1
	generated := 0
	e.mgr.cfg.PlanGenerator = planCompletionFunc(func(context.Context, string) (string, error) { generated++; return replayPlanFixture, nil })
	e.mgr.cfg.PlanReviewer = fixedPlanCompletion(rejectedReplayReview)
	refused, err := e.mgr.Plan(context.Background(), replayRequest())
	if err != nil || refused.Valid {
		t.Fatalf("want a refused plan: %+v %v", refused, err)
	}
	if _, err := e.mgr.Plan(context.Background(), replayRequest()); err != nil || generated != 1 {
		t.Fatalf("same build re-planned a refusal: generated=%d %v", generated, err)
	}
	build = "fixed"
	e.mgr.cfg.PlanReviewer = fixedPlanCompletion(replayReviewFixture)
	approved, err := e.mgr.Plan(context.Background(), replayRequest())
	if err != nil {
		t.Fatal(err)
	}
	if !approved.Valid || generated != 2 {
		t.Fatalf("changed planner replayed the refusal: generated=%d %+v", generated, approved)
	}
	build = "later"
	e.mgr.cfg.PlanGenerator = planCompletionFunc(func(context.Context, string) (string, error) { t.Fatal("approved plan regenerated"); return "", nil })
	e.mgr.cfg.PlanReviewer = planCompletionFunc(func(context.Context, string) (string, error) { t.Fatal("approved plan reviewed again"); return "", nil })
	replayed, err := e.mgr.Plan(context.Background(), replayRequest())
	if err != nil || replayed.ArtifactHash != approved.ArtifactHash {
		t.Fatalf("approved receipt not replayed: %+v %v", replayed, err)
	}
}
