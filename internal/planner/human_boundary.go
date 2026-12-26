package planner

import (
	"fmt"
	"slices"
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
	// Retained automatic work the refinement folded into another task. A
	// neighbour is not an owner decision, so a merge repair may remove it; the
	// edges that pointed at it follow the task that took it over.
	absorbed := foldedNeighbours(original, refined, retained, present, taskIDs)
	taskID := func(id string) string {
		if next, ok := taskIDs[id]; ok {
			return next
		}
		if next, ok := absorbed[id]; ok {
			return next
		}
		return id
	}
	if len(absorbed) > 0 {
		// No task of the refined plan may keep an edge to an id that is gone.
		for i := range refined.Stories {
			for j := range refined.Stories[i].Tasks {
				t := &refined.Stories[i].Tasks[j]
				var deps []string
				for _, dep := range t.DependsOn {
					dep = taskID(dep)
					if dep != "" && dep != t.ID && !slices.Contains(deps, dep) {
						deps = append(deps, dep)
					}
				}
				if !slices.Equal(deps, t.DependsOn) {
					t.DependsOn = deps
				}
			}
		}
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
			// Automatic work the refinement dropped outright has nothing left
			// to check; its edges were removed above.
			if gone, ok := absorbed[t.ID]; ok && gone == "" {
				continue
			}
			// A story split may move the task to another story. Resolve by
			// identity across the plan; an id held twice is ambiguous.
			next, home, count := findTaskAnywhere(refined, taskID(t.ID))
			if count > 1 {
				return fmt.Errorf("refinement left task %s ambiguous across the plan", t.ID)
			}
			// Work that only waits on the owner's answer may go when the
			// refinement replaced it. The plan structure decides, never the
			// review's prose: a review citing the ID to describe a problem is
			// not asking for its removal. A drop nothing replaces is loss and
			// stays refused. A task the boundary itself needs never goes this
			// way; whether it may be dropped is foldedNeighbours' decision.
			// The same ID is not the same work: a dependent of the boundary
			// whose ID now names a task that no longer carries its
			// description (its title when it has none) is unrelated work that took the ID, and the original
			// work is lost.
			if next != nil && t.Mode != TaskModeHITL && (strings.TrimSpace(t.Title) != "" || strings.TrimSpace(t.Description) != "") &&
				slices.ContainsFunc(t.DependsOn, func(dep string) bool {
					od, _, _ := findTaskAnywhere(original, dep)
					return od != nil && od.Mode == TaskModeHITL
				}) {
				ti, d := strings.TrimSpace(t.Title), strings.TrimSpace(t.Description)
				// The description is the work; a title alone is not. A task with no
				// description has no work to compare, so it stays the same task only
				// when its title is kept and no description naming work was added.
				if (d != "" && !strings.Contains(next.Description, d)) || (d == "" && (!strings.EqualFold(ti, strings.TrimSpace(next.Title)) || strings.TrimSpace(next.Description) != "")) {
					return fmt.Errorf("refinement removed task %s around a retained human boundary", t.ID)
				}
			}
			if next == nil && t.Mode != TaskModeHITL {
				var gates, preds []string
				dependent, needed := false, false
				for _, dep := range t.DependsOn {
					if od, _, _ := findTaskAnywhere(original, dep); od != nil && od.Mode == TaskModeHITL {
						dependent = true
						gates = append(gates, taskID(dep))
					}
					preds = append(preds, taskID(dep))
				}
				for _, b := range boundaries {
					if bt, _, _ := findTaskAnywhere(original, b); bt != nil && slices.Contains(bt.DependsOn, t.ID) {
						needed = true
					}
				}
				// Every predecessor must survive, and none may be left to
				// point at the removed ID: a replacement cannot be shown to
				// cover work whose predecessors were also removed.
				for _, p := range preds {
					if _, _, n := findTaskAnywhere(refined, p); n != 1 {
						dependent = false
					}
				}
				for _, rs := range refined.Stories {
					for _, rt := range rs.Tasks {
						if slices.Contains(rt.DependsOn, t.ID) {
							dependent = false
						}
					}
				}
				covers := func(deps []string) bool {
					return !slices.ContainsFunc(preds, func(p string) bool { return !slices.Contains(deps, p) })
				}
				// Waiting on the same predecessors, or sharing a script or a path,
				// says nothing about the work: unrelated tasks share all three.
				// The replacement must carry the dropped task's own description
				// and its verification script and paths. A dropped task without
				// a description has nothing to correspond by, so its drop stays
				// refused.
				carries := func(rt Task) bool {
					d := strings.TrimSpace(t.Description)
					if d == "" || !strings.Contains(rt.Description, d) {
						return false
					}
					if s := strings.TrimSpace(t.VerificationScript); s != "" && strings.TrimSpace(rt.VerificationScript) != s {
						return false
					}
					return !slices.ContainsFunc(t.AllowedPaths, func(p string) bool { return !slices.Contains(rt.AllowedPaths, p) })
				}
				replaced := false
				for _, rs := range refined.Stories {
					for _, rt := range rs.Tasks {
						if rt.ID == t.ID || !covers(proposed[rt.ID]) || !carries(rt) {
							continue
						}
						// Already waiting for the same work before the
						// refinement: not a replacement it made.
						if ot, _, _ := findTaskAnywhere(original, rt.ID); ot != nil && covers(ot.DependsOn) {
							continue
						}
						replaced = true
					}
				}
				if dependent && !needed && replaced {
					for _, os := range original.Stories {
						for _, ot := range os.Tasks {
							if rt, _, n := findTaskAnywhere(refined, taskID(ot.ID)); n == 1 && slices.Contains(ot.DependsOn, t.ID) {
								for _, g := range gates {
									if _, _, n := findTaskAnywhere(refined, g); n == 1 && !slices.Contains(rt.DependsOn, g) {
										rt.DependsOn = append(rt.DependsOn, g)
									}
								}
							}
						}
					}
					continue
				}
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
				if _, renumbered := taskIDs[t.ID]; !renumbered && !splitFrom(refined, proposed, home, s) {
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
				if present[dep] && dep != next.ID && !slices.Contains(next.DependsOn, dep) {
					next.DependsOn = append(next.DependsOn, dep)
				}
			}
		}
	}
	return nil
}

// foldedNeighbours finds retained automatic tasks missing from the refinement
// and maps each to the automatic task that took it over: a task that waited on
// the removed one and now waits on everything the removed one waited on, or
// that names the removed id. A neighbour with no such task was dropped and maps
// to "", so edges to it are removed. A human task is never folded or dropped,
// and neither is a direct dependent of one: that work waits on the owner's
// answer and may go only when the refinement replaced it, which the retained
// task check decides.
func foldedNeighbours(original, refined *ProjectPlan, retained, present map[string]bool, renumbered map[string]string) map[string]string {
	out := map[string]string{}
	for _, s := range original.Stories {
		for _, x := range s.Tasks {
			if !retained[x.ID] || x.Mode == TaskModeHITL || present[x.ID] {
				continue
			}
			if _, moved := renumbered[x.ID]; moved {
				continue
			}
			if slices.ContainsFunc(x.DependsOn, func(dep string) bool {
				h, _, _ := findTaskAnywhere(original, dep)
				return h != nil && h.Mode == TaskModeHITL
			}) {
				continue
			}
			var xdeps []string
			for _, d := range x.DependsOn {
				if present[d] {
					xdeps = append(xdeps, d)
				}
			}
			for _, os := range original.Stories {
				for _, y := range os.Tasks {
					if y.ID == x.ID || !present[y.ID] || y.Mode == TaskModeHITL {
						continue
					}
					cur, _, n := findTaskAnywhere(refined, y.ID)
					if n != 1 || cur.Mode == TaskModeHITL {
						continue
					}
					waited := slices.Contains(y.DependsOn, x.ID) && len(xdeps) > 0 &&
						!slices.ContainsFunc(xdeps, func(d string) bool { return d != y.ID && !slices.Contains(cur.DependsOn, d) })
					named := strings.Contains(cur.Title+"\n"+cur.Description+"\n"+cur.TechnicalStrategy, x.ID)
					if waited || named {
						if _, taken := out[x.ID]; !taken {
							out[x.ID] = y.ID
						}
					}
				}
			}
			if _, taken := out[x.ID]; !taken && droppedInPlace(original, refined, s, x) {
				out[x.ID] = ""
			}
		}
	}
	return out
}

// droppedInPlace reports whether a dropped automatic neighbour x of story s may
// simply go: its story is still in the plan and every human task that waited on
// it, in whichever story, is still in its own original story under its own id.
// A boundary that moved, was renumbered or lost its story is a restructuring
// whose neighbours cannot be judged here.
func droppedInPlace(original, refined *ProjectPlan, s Story, x Task) bool {
	if !slices.ContainsFunc(refined.Stories, func(rs Story) bool { return rs.ID == s.ID }) {
		return false
	}
	for _, os := range original.Stories {
		for _, h := range os.Tasks {
			if h.Mode != TaskModeHITL || !slices.Contains(h.DependsOn, x.ID) {
				continue
			}
			_, home, n := findTaskAnywhere(refined, h.ID)
			if n != 1 || home != os.ID {
				return false
			}
		}
	}
	return true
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
// when exactly one new HITL task carries its decision_reason word for word; the
// other tasks of its story are followed through the same id prefix. Anything
// less certain stays a removal.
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
			reason := strings.TrimSpace(t.DecisionReason)
			if t.Mode != TaskModeHITL || reason == "" {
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
			var matches [][2]string
			for _, ns := range refined.Stories {
				for _, nt := range ns.Tasks {
					if nt.Mode == TaskModeHITL && !known[nt.ID] && strings.TrimSpace(nt.DecisionReason) == reason {
						matches = append(matches, [2]string{ns.ID, nt.ID})
					}
				}
			}
			if len(matches) != 1 {
				continue
			}
			tasks[t.ID] = matches[0][1]
			if matches[0][0] != s.ID && !keptStories[s.ID] {
				stories[s.ID] = matches[0][0]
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
