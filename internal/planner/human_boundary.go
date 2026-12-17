package planner

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// ExecutionMetadata uses the existing native task metadata in both import paths.
// Missing reasons never convert retained legacy HITL work into automatic work.
func (t Task) ExecutionMetadata() map[string]interface{} {
	if t.Mode == "" && t.DecisionReason == "" && t.DecisionRef == "" && len(t.AllowedPaths) == 0 {
		return nil
	}
	m := map[string]interface{}{"mode": t.Mode}
	if len(t.AllowedPaths) > 0 {
		m["allowed_paths"] = append([]string(nil), t.AllowedPaths...)
	}
	if t.DecisionReason != "" {
		m["decision_reason"] = t.DecisionReason
	}
	if t.DecisionRef != "" {
		m["decision_ref"] = t.DecisionRef
	}
	return m
}

// LintHumanBoundaries checks newly reviewed plans, not retained task ledgers.
// Whether the reason is justified still requires independent plan review.
func LintHumanBoundaries(plan *ProjectPlan) []string {
	var issues []string
	for _, s := range plan.Stories {
		for _, t := range s.Tasks {
			switch t.Mode {
			case TaskModeHITL:
				if strings.TrimSpace(t.DecisionReason) == "" {
					issues = append(issues, t.ID+": HITL requires a concrete decision_reason")
				}
			case "", TaskModeAFK:
				if t.DecisionReason != "" || t.DecisionRef != "" {
					issues = append(issues, t.ID+": decision metadata requires HITL mode")
				}
			default:
				issues = append(issues, t.ID+": unknown execution mode")
			}
		}
	}
	return issues
}

// Refinement is not an owner answer. Keep retained boundary identities and the
// graph around them; a rejected refinement cannot replace the original plan.
//
// A refinement that rewords a retained boundary, or drops an edge around it,
// gets the original back rather than refusing the whole plan: the model was
// asked to fix review findings, not to decide what the owner is asked, and
// refusing stopped an otherwise sound repair on a changed sentence
// ("refinement changed retained human boundary T-US-025-002"). Only removing
// retained work is refused, since restoring it would mean guessing where it
// now belongs.
func preserveHumanBoundaries(original, refined *ProjectPlan) error {
	original, replaced := settleReusedBoundaries(original, refined)
	retained := map[string]bool{}
	for _, story := range original.Stories {
		for _, task := range story.Tasks {
			if task.Mode == TaskModeHITL {
				retained[task.ID] = true
			}
		}
	}
	if len(retained) == 0 {
		return nil
	}
	// Retain the boundary's direct neighbours: the work the owner decides on
	// and the work that waits for the answer. Not the whole connected graph.
	// A plan ending in owner acceptance is connected almost end to end, and
	// freezing all of it refused every review asking to merge an
	// implementation task with its verification ("refinement removed task
	// T-US-013-002"), so the plan could never be repaired at all.
	boundaries := make([]string, 0, len(retained))
	for id := range retained {
		boundaries = append(boundaries, id)
	}
	for _, story := range original.Stories {
		for _, task := range story.Tasks {
			if slices.ContainsFunc(task.DependsOn, func(dep string) bool { return slices.Contains(boundaries, dep) }) {
				retained[task.ID] = true
			}
			if slices.Contains(boundaries, task.ID) {
				for _, dep := range task.DependsOn {
					retained[dep] = true
				}
			}
		}
	}
	stories := map[string]*Story{}
	present := map[string]bool{}
	for i := range refined.Stories {
		stories[refined.Stories[i].ID] = &refined.Stories[i]
		for _, task := range refined.Stories[i].Tasks {
			present[task.ID] = true
		}
	}
	storyIDs, taskIDs := renumbering(original, refined, present)
	storyID := func(id string) string {
		if next, ok := storyIDs[id]; ok {
			return next
		}
		return id
	}
	taskID := func(id string) string {
		if next, ok := taskIDs[id]; ok {
			return next
		}
		return id
	}
	// Edges as the refinement proposed them: restoring edges below must not
	// make a story look tied to the original one.
	proposed := map[string][]string{}
	for _, rs := range refined.Stories {
		proposed[rs.ID] = append([]string(nil), rs.DependsOn...)
		for _, rt := range rs.Tasks {
			proposed[rt.ID] = append(proposed[rt.ID], rt.DependsOn...)
		}
	}
	originalStories := map[string]bool{}
	for _, s := range original.Stories {
		originalStories[s.ID] = true
	}
	for _, s := range original.Stories {
		if !slices.ContainsFunc(s.Tasks, func(task Task) bool { return retained[task.ID] }) {
			continue
		}
		nextStory, ok := stories[storyID(s.ID)]
		if !ok {
			return fmt.Errorf("refinement removed story %s around a retained human boundary", s.ID)
		}
		for _, dep := range s.DependsOn {
			dep = storyID(dep)
			if _, ok := stories[dep]; ok && !slices.Contains(nextStory.DependsOn, dep) {
				nextStory.DependsOn = append(nextStory.DependsOn, dep)
			}
		}
		for _, t := range s.Tasks {
			if !retained[t.ID] {
				continue
			}
			// A story split may move the task to another story. Resolve by
			// identity across the plan; an id held twice is ambiguous.
			next, home, count := findTaskAnywhere(refined, taskID(t.ID))
			if count > 1 {
				return fmt.Errorf("refinement left task %s ambiguous across the plan", t.ID)
			}
			if next == nil {
				return fmt.Errorf("refinement removed task %s around a retained human boundary", t.ID)
			}
			// Only the task's own story, its renumber target or a story the
			// split created may hold it; another existing story is an
			// unrelated move.
			if home != nextStory.ID {
				if originalStories[home] {
					return fmt.Errorf("refinement moved task %s into unrelated story %s", t.ID, home)
				}
				// A task that kept its id into a new story is a split only if
				// that story is tied to the original one; a task renumbered by
				// its exact decision_reason is its own evidence.
				if _, renumbered := taskIDs[t.ID]; !renumbered && !replaced[t.ID] && !splitFrom(refined, proposed, home, s) {
					return fmt.Errorf("refinement moved task %s into unrelated new story %s", t.ID, home)
				}
			}
			if t.Mode == TaskModeHITL {
				// What the owner is asked stays; how the agent carries it out
				// is the refinement's to correct. Restoring the strategy too
				// returned a refused instruction (safe_commit in an acceptance
				// task, openexec b5b5611a) to every fresh plan, so review
				// could never approve one.
				next.Mode, next.DecisionReason, next.DecisionRef = t.Mode, t.DecisionReason, t.DecisionRef
				next.Description = t.Description
			}
			// An edge to work refinement was free to merge away is not restored;
			// it would point at a task that no longer exists.
			for _, dep := range t.DependsOn {
				dep = taskID(dep)
				if present[dep] && !slices.Contains(next.DependsOn, dep) {
					next.DependsOn = append(next.DependsOn, dep)
				}
			}
		}
	}
	return nil
}

// splitFrom reports whether story home is tied to the original story: it
// depends on it, or one of its tasks depends on one of the original's tasks.
func splitFrom(refined *ProjectPlan, proposed map[string][]string, home string, orig Story) bool {
	for _, hs := range refined.Stories {
		if hs.ID != home {
			continue
		}
		if slices.Contains(proposed[hs.ID], orig.ID) {
			return true
		}
		for _, ht := range hs.Tasks {
			for _, ot := range orig.Tasks {
				if slices.Contains(proposed[ht.ID], ot.ID) {
					return true
				}
			}
		}
	}
	return false
}

func findTask(s *Story, id string) *Task {
	if i := slices.IndexFunc(s.Tasks, func(c Task) bool { return c.ID == id }); i >= 0 {
		return &s.Tasks[i]
	}
	return nil
}

// findTaskAnywhere returns the first task with the id, its story id and how
// many tasks in the whole plan carry that id.
func findTaskAnywhere(p *ProjectPlan, id string) (task *Task, storyID string, count int) {
	for i := range p.Stories {
		for j := range p.Stories[i].Tasks {
			if p.Stories[i].Tasks[j].ID == id {
				if task == nil {
					task, storyID = &p.Stories[i].Tasks[j], p.Stories[i].ID
				}
				count++
			}
		}
	}
	return task, storyID, count
}

// renumbering finds a retained boundary that refinement only renumbered. A
// review may ask for new ids, for instance when the plan reuses story ids
// already committed on the branch for different work, and renaming the story
// renames every task in it ("refinement removed story US-009" for a plan whose
// owner acceptance came back unchanged as US-019). The boundary is the same
// when replacementBoundary names a new task for it; the other tasks of its story
// are followed through the same id prefix. Anything less certain stays a
// removal.
func renumbering(original, refined *ProjectPlan, present map[string]bool) (stories, tasks map[string]string) {
	stories, tasks = map[string]string{}, map[string]string{}
	keptStories := map[string]bool{}
	for _, rs := range refined.Stories {
		keptStories[rs.ID] = true
	}
	known := map[string]bool{}
	for _, s := range original.Stories {
		for _, t := range s.Tasks {
			known[t.ID] = true
		}
	}
	for _, s := range original.Stories {
		for _, t := range s.Tasks {
			if t.Mode != TaskModeHITL || strings.TrimSpace(t.DecisionReason) == "" {
				continue
			}
			// The boundary kept its id but its story was renumbered around it
			// ("refinement removed story US-009" for a plan that returned
			// T-US-009-003 unchanged inside US-019).
			if present[t.ID] {
				// A story that still exists was split, not renumbered.
				if keptStories[s.ID] {
					continue
				}
				for _, ns := range refined.Stories {
					if ns.ID != s.ID && slices.ContainsFunc(ns.Tasks, func(nt Task) bool { return nt.ID == t.ID }) {
						stories[s.ID] = ns.ID
					}
				}
				continue
			}
			next, home := replacementBoundary(original, refined, t)
			if next == nil {
				continue
			}
			tasks[t.ID] = next.ID
			if home.ID != s.ID && !keptStories[s.ID] {
				stories[s.ID] = home.ID
			}
		}
	}
	for _, s := range original.Stories {
		next, ok := stories[s.ID]
		if !ok {
			continue
		}
		for _, t := range s.Tasks {
			if _, mapped := tasks[t.ID]; mapped || present[t.ID] {
				continue
			}
			candidate := strings.Replace(t.ID, "-"+s.ID+"-", "-"+next+"-", 1)
			if candidate != t.ID && present[candidate] && !known[candidate] {
				tasks[t.ID] = candidate
			}
		}
	}
	return stories, tasks
}

// settleReusedBoundaries handles a boundary whose id the refinement gave to
// different agent work. Writing the boundary back onto that id made the work an
// owner step: lennot T-US-083-001 on 12-12 ("Rewrite D1.sh …") came back with
// the draft's deploy question as its description and mode hitl, and kuvalinkki
// T-US-016-001 and T-US-023-001 were answered by assumption and closed with
// their code never written. The work keeps its id. The boundary follows the new
// task replacementBoundary names for it; any other new question leaves it
// unanswered, so it is kept under a fresh id beside the work and the owner is
// still asked. The caller's plan is not changed; a copy is returned when
// anything moves, with the ids of the replacements boundaries moved onto.
func settleReusedBoundaries(original, refined *ProjectPlan) (*ProjectPlan, map[string]bool) {
	ids := map[string]bool{}
	for _, s := range original.Stories {
		for _, t := range s.Tasks {
			ids[t.ID] = true
		}
	}
	present := map[string]bool{}
	for _, s := range refined.Stories {
		for _, t := range s.Tasks {
			present[t.ID] = true
		}
	}
	renamed := map[string]string{}
	replaced := map[string]bool{}
	for _, s := range original.Stories {
		for _, t := range s.Tasks {
			if t.Mode != TaskModeHITL || !present[t.ID] {
				continue
			}
			next, home := refinedTask(refined, t.ID)
			if next == nil || !reusedForOtherWork(t, *next) {
				continue
			}
			if same, _ := replacementBoundary(original, refined, t); same != nil {
				renamed[t.ID], replaced[same.ID] = same.ID, true
				continue
			}
			fresh := freshTaskID(t.ID, present, ids)
			present[fresh] = true
			renamed[t.ID] = fresh
			target := home
			for i := range refined.Stories {
				if refined.Stories[i].ID == s.ID {
					target = &refined.Stories[i]
				}
			}
			kept := t
			kept.ID, kept.DependsOn = fresh, nil
			target.Tasks = append(target.Tasks, kept)
		}
	}
	if len(renamed) == 0 {
		return original, replaced
	}
	copied := *original
	copied.Stories = make([]Story, len(original.Stories))
	for i, s := range original.Stories {
		s.Tasks = nil
		for _, t := range original.Stories[i].Tasks {
			if fresh, ok := renamed[t.ID]; ok {
				t.ID = fresh
			}
			var deps []string
			for _, dep := range t.DependsOn {
				if fresh, ok := renamed[dep]; ok {
					dep = fresh
				}
				deps = append(deps, dep)
			}
			t.DependsOn = deps
			s.Tasks = append(s.Tasks, t)
		}
		copied.Stories[i] = s
	}
	return &copied, replaced
}

// replacementBoundary returns the new task, and its story, that is the same
// decision as boundary: the only new HITL task carrying its decision_reason
// word for word, naming no other decision_ref, when no second boundary shares
// that reason. It returns nil when that is not established.
func replacementBoundary(original, refined *ProjectPlan, boundary Task) (*Task, *Story) {
	reason := strings.TrimSpace(boundary.DecisionReason)
	if reason == "" {
		return nil, nil
	}
	known := map[string]bool{}
	sharing := 0
	for _, s := range original.Stories {
		for _, t := range s.Tasks {
			known[t.ID] = true
			if t.Mode == TaskModeHITL && strings.TrimSpace(t.DecisionReason) == reason {
				sharing++
			}
		}
	}
	var match *Task
	var home *Story
	matches := 0
	for i := range refined.Stories {
		for j := range refined.Stories[i].Tasks {
			t := &refined.Stories[i].Tasks[j]
			if t.Mode == TaskModeHITL && !known[t.ID] && strings.TrimSpace(t.DecisionReason) == reason {
				match, home = t, &refined.Stories[i]
				matches++
			}
		}
	}
	if sharing != 1 || matches != 1 ||
		(boundary.DecisionRef != "" && match.DecisionRef != "" && match.DecisionRef != boundary.DecisionRef) {
		return nil, nil
	}
	return match, home
}

// reusedForOtherWork reports whether the refinement put different agent work
// under a boundary's id: it is no longer HITL and its title changed. A boundary
// the refinement only switched to afk keeps its title and is restored as before.
func reusedForOtherWork(boundary, next Task) bool {
	return next.Mode != TaskModeHITL && strings.TrimSpace(next.Title) != strings.TrimSpace(boundary.Title)
}

func refinedTask(plan *ProjectPlan, id string) (*Task, *Story) {
	for i := range plan.Stories {
		for j := range plan.Stories[i].Tasks {
			if plan.Stories[i].Tasks[j].ID == id {
				return &plan.Stories[i].Tasks[j], &plan.Stories[i]
			}
		}
	}
	return nil, nil
}

// freshTaskID numbers a kept boundary after its id's family: the first
// T-US-083-NNN after T-US-083-001 that neither plan uses.
func freshTaskID(id string, taken ...map[string]bool) string {
	used := func(candidate string) bool {
		return slices.ContainsFunc(taken, func(m map[string]bool) bool { return m[candidate] })
	}
	if cut := strings.LastIndex(id, "-"); cut > 0 {
		prefix, digits := id[:cut+1], id[cut+1:]
		if n, err := strconv.Atoi(digits); err == nil {
			for n++; ; n++ {
				if candidate := fmt.Sprintf("%s%0*d", prefix, len(digits), n); !used(candidate) {
					return candidate
				}
			}
		}
	}
	for n := 2; ; n++ {
		if candidate := fmt.Sprintf("%s-%d", id, n); !used(candidate) {
			return candidate
		}
	}
}
