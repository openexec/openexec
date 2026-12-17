package planner

import (
	"fmt"
	"strings"

	"github.com/openexec/openexec/internal/contracts"
)

// CompletionContractSection returns a markdown block to be appended to
// the implement-stage prompt whenever the current feature has a
// feature_completeness_contracts entry. The block tells the model that
// the listed operations MUST be fully implemented end-to-end because a
// generated Vitest contract test will exercise each one against a real
// database.
//
// If feature is empty or the feature has no operations, the returned
// string is empty so callers can safely append unconditionally.
func CompletionContractSection(feature string, ops []contracts.Operation) string {
	if feature == "" || len(ops) == 0 {
		return ""
	}

	var sb strings.Builder
	sb.WriteString("\n## Completion Contract\n")
	fmt.Fprintf(&sb, "You are implementing the %q feature. The following operations MUST be fully implemented end-to-end. Stubbed handlers, mock arrays, hardcoded responses, and \"not implemented\" returns will fail the quality gates and the build will be rejected.\n\n", feature)
	sb.WriteString("Operations required:\n")
	for _, op := range ops {
		mutates := "[]"
		if len(op.Mutates) > 0 {
			mutates = "[" + strings.Join(op.Mutates, ", ") + "]"
		}
		fmt.Fprintf(&sb, "- %s %s (%s) — mutates: %s, must_persist: %v\n", op.Method, op.Path, op.ID, mutates, op.MustPersist)
	}
	sb.WriteString("\nFor every mutating operation, the generated contract tests will:\n")
	sb.WriteString("1. Call the endpoint with valid input and assert 2xx\n")
	sb.WriteString("2. Query the database directly afterward to prove the row exists (NO STUBS)\n")
	sb.WriteString("3. Test unauthenticated access returns 401\n")
	sb.WriteString("4. Fire N parallel requests to verify concurrency safety\n\n")
	sb.WriteString("These tests run against a real Postgres via testcontainers. You cannot fake them.\n")
	return sb.String()
}

// RequirementIdentityRule is shared by generation, review and refinement. A
// plan has one requirement field per story; fields outside the output format are
// dropped before review, so a reviewer demanding an alias table the planner
// cannot deliver rejects every refinement (openexec 94baf180, three plans).
const RequirementIdentityRule = `REQUIREMENT IDENTITY:
requirement_id MUST be a scalar JSON string, never an array, even when reviewer
prose requests multiple structured references. The declared schema takes
precedence. Preserve every requirement's coverage in the stories and their
acceptance criteria; do not drop mappings or concatenate IDs into a fake ID.
Split stories where necessary to represent distinct requirement identities.
A story's "requirement_id" is the identifier the intent itself gives that
requirement, copied verbatim: a REQ-XXX where the intent numbers requirements,
otherwise its accepted condition id (for example "routing"). Never invent
REQ-XXX aliases for identifiers the intent already has, and never add fields
the output format does not list (an alias table, "maps_to"): they are dropped
before review. A requirement_id equal to the intent's identifier IS the
structured mapping; do not ask for another.
For an enabling story with no accepted requirement of its own, use the empty
string "". The schema normalizes null and an omitted requirement_id to "" before
review and persistence. These mean the same absence of a requirement mapping;
do not reject an enabling story merely because null became "", and do not
request JSON null as a correction to that canonical empty string. Keep the
story's contract consistent with this representation. Real accepted requirement
identifiers must still be preserved and covered.
`

// CandidateCommitRule keeps task planning within the caller's existing commit
// policy. The Console commits its candidate; standalone workflows may delegate
// safe_commit to a task. A universal commit mandate contradicts the former.
const CandidateCommitRule = `CANDIDATE COMMIT OWNERSHIP:
Follow the commit policy of the supplied intent and execution workflow. When
Agent Console or another coordinator owns candidate commits, tasks implement
and verify changes and leave candidate commits to that coordinator. Do not
instruct those tasks to call safe_commit or make any other commit, including
preparation commits. When the workflow delegates task commits and safe_commit
is available, use it with the actual owning story_id and task_id for verified
changes. Never invent commit authority or an owning story. Complete autonomous
preparation before a retained human acceptance boundary; the acceptance task
must not mutate or commit the exact candidate it asks the owner to accept.
`

// RepositoryScopeRule is shared by every planning path. A plan runs in one
// repository's candidate; a task whose files live in another repository can
// neither be done nor verified there, and three Goals stopped on one
// (openexec a8afdf3e twice, 21d181ed US-015 asking for agent-console changes).
const RepositoryScopeRule = `REPOSITORY SCOPE:
Every task changes and verifies files in THIS repository only; its
verification_script reads nothing from another checkout. Work the intent
needs in another repository is not a task here: name it in the owning story's
contract as a follow-up for that repository, and plan this repository's side
so it is complete and verifiable on its own. Reject any task that edits,
builds or verifies another repository.
`

// DeliveryEvidenceRule is shared by every planning path. Tasks finish before
// the coordinator delivers, so a task that must show evidence only the merged,
// deployed and running candidate can produce never finishes, and a reviewer
// rightly refuses it; three fresh plans in a row were refused for exactly that
// (openexec f5cae74f, run ff3c0c5e). The coordinator's Goal review closes such
// conditions after delivery.
const DeliveryEvidenceRule = `DELIVERY-ORDERED EVIDENCE:
Tasks finish before the coordinator publishes, merges, deploys or restarts the
candidate, and no task can perform those effects. Evidence that only the
delivered, running candidate can produce (its served revision, live or
production behaviour, a restart of the serving system, dogfood records made by
the new code) is never a task's acceptance criterion or verification. Tasks
implement the change and prove it against the candidate with executable
regressions, and may build the export or check that will gather the live
evidence. Name the live evidence in the owning story's contract as verified by
the coordinator's Goal review after delivery; that review plans any remaining
gap. Evidence the running system already holds may be read by a task through
an authorized read-only route. Do not reject a plan for leaving
delivery-ordered evidence to the Goal review, and do not admit only a
discovery story while every implementation story waits for evidence that
cannot exist before delivery.
`

// HumanBoundaryRule is shared by generation, review and refinement. Classification
// describes required owner input; it never grants permission for an effect.
const HumanBoundaryRule = `EXECUTION AND HUMAN BOUNDARIES:
For each implementation task, supply allowed_paths: an array of exact repository-relative files or explicit directory prefixes ending in /. Include bounded implementation and repair files within the accepted contract. These paths do not grant effects or owner authority. Never use missing scope, dot paths, absolute paths or wildcards to mean the whole repository. The independent plan reviewer must check the scope against the task and accepted outcome.
Use mode "afk" for planning, ordering, implementation, automated QA, independent
agent review, ordinary repairs and bounded experiments within the accepted goal.
Use mode "hitl" only for an unresolved owner preference, a material goal or
completion-criteria change, missing authority or resources, credentials/access,
or an action only the human can perform. Planning and QA are not inherently HITL.
For each HITL task, supply decision_reason explaining the specific unresolved
boundary and decision_ref if an existing request is known. Never invent approval,
credentials or a decision reference. Keep preparation runnable before the boundary;
make only work requiring the answer depend on the HITL task. Preserve existing
HITL task identity, reason, decision reference and dependencies during refinement,
including legacy HITL without metadata. An agent cannot reconcile away a human
boundary. A review may ask to move, re-scope or better justify a retained HITL task, but never to delete it, and never to drop the human work it stands for or narrow the accepted scope; refinement keeps every retained HITL task. Goal acceptance does not authorize arbitrary spend, publication,
messages, destructive actions or privilege expansion. Check actual effect authority.
Do not include secrets in decision reasons or references.
`

// OutcomeShapeRule is shared by generation, review and refinement of
// multi-story plans; LintOutcomeShape refuses plans that break its structure.
// A finished plan whose tasks each passed review on fixtures, while the
// owner's first real input produced nothing, is what it prevents: the first
// end-to-end run was the owner's upload, and billing was done before the core
// worked (laskenta/Kanavat, 2026-10-23).
const OutcomeShapeRule = `OUTCOME SHAPE (plans with two or more implementation stories):
1. BASELINE FIRST: Before planning a build, record in the plan's "baseline"
   object what the cheapest approach gives on the real example: "approach"
   (for example one chat with a current frontier model, an existing tool or a
   short script), "result" (what it produces), "bar" (how this plan beats that
   result, measurably), "verdict" ("build", "build_on_baseline" or
   "do_not_build") and "source" (where in the intent or repository the
   evidence comes from). Use only evidence the intent or repository supplies;
   never call an external or billed model to produce it. When the baseline is
   good enough, recommend "do_not_build" or "build_on_baseline" instead of a
   plan that only re-creates it. Write it so the owner can read it as one short
   paragraph. The baseline records reasoning; it does not prove usefulness.
2. WALKING SKELETON FIRST: Give every story a "role": "study", "skeleton",
   "core", "infrastructure", "prerequisite" or "validation". The first
   implementation story is the "skeleton": the thinnest end-to-end slice that
   runs on the real example input (input -> result -> preview or deployed
   candidate), however crude. Its "real_example" names that input by path,
   URL or name and never contains it: at most 300 runes on a single line
   (describe the input in the story's contract, not in "real_example"). If the intent names no real example,
   reference the most realistic input it or the repository supplies and say so
   in the story's contract. The skeleton depends only on study or prerequisite
   stories. Never start a plan with layers (models, storage, accounts) that
   have no end-to-end slice before them.
3. CORE BEFORE INFRASTRUCTURE: Billing, accounts or tenancy hardening,
   commercial work and production operations are "infrastructure": they
   depend, directly or through other stories, on the skeleton, and carry a
   "role_reason". Work the skeleton itself needs, such as tenant isolation
   for a private real example, or an order the owner stated, is a
   "prerequisite" with a "role_reason" naming why; keep owner-stated tasks and
   dependencies as stated. Cut stories by outcome, not by brief section: each
   one measurably improves the end-to-end result, or is infrastructure with
   its reason.
Roles are declared, not inferred from titles; the reviewer judges whether
each role and reason is honest, and refuses a plan that mislabels work to
satisfy this shape.
`

const StoryGenerationPrompt = `You are a software architect generating user stories from an intent document.

Analyze the intent document below and generate a JSON array of user stories.

RULES:
1. Create ONE story per requirement in the document (see REQUIREMENT IDENTITY below).
2. PROJECT CONTEXT EVALUATOR: Determine if this is a Greenfield (new) or Existing project based on the intent.
3. MANDATORY STUDY PHASE (Existing Projects): If the intent is for an existing project (fixing, refactoring, or adding a feature to an existing codebase), the VERY FIRST story MUST be a "Codebase Study & Mapping" story. 
   - This Study story must depend on nothing.
   - ALL subsequent implementation stories MUST depend on this Study story.
   - The Study story tasks must focus on reading existing files, mapping dependencies, and documenting APIs into the knowledge base before any code is changed.
   - The Study story MUST include a task that writes durable documentation into the repository (docs/ARCHITECTURE.md: module map, key APIs, data flow, conventions). The knowledge base is not readable outside OpenExec — repo docs are what lightweight sessions and humans rely on later.
4. DYNAMIC TASK SIZING: Evaluate the complexity of the requirement:
   - For SIMPLE fixes/features (e.g., changing a YAML file, fixing a specific UI bug, updating a single component): Create exactly ONE "Chassis" task per story. A Chassis task combines Diagnose, Implement, and Verify into a single, cohesive unit to reduce orchestrator overhead.
   - For COMPLEX refactors/features (e.g., massive architectural changes, cross-cutting concerns): Decompose into VERTICAL SLICES (rule 5). Each task is one thin slice that diagnoses, implements, and verifies its own scope. Do NOT emit separate Diagnose/Implement/Verify phase tasks — phases delay feedback until the last phase.
5. VERTICAL SLICES (TRACER BULLETS): Slice work vertically across system layers, never horizontally by layer:
   - Each task must cross ALL the layers its feature needs (e.g., schema → service → API → UI) and end in something runnable and verifiable.
   - NEVER create layer-by-layer tasks ("all schema changes", then "all API endpoints", then "all UI"): horizontal slicing means nothing is testable end-to-end until the last layer lands.
   - The FIRST slice of a story must be the thinnest possible end-to-end path through the feature (a tracer bullet). Later slices add depth to that already-working path.
6. PARALLELISM: Maximize parallelism where possible. Only add depends_on between stories when there is a true data or artifact dependency (e.g., Story B needs files created by Story A). Stories that are orthogonal (touching different files/modules) MUST NOT depend on each other.
7. GOAL LINKING: Every story must include a "goal_id" (G-001, etc.). If a goal has no stories, the project fails.
8. VERIFIABILITY: Every story MUST have an executable 'verification_script' (shell command) that specifically verifies the GOAL it is linked to and FAILS LOUDLY when the goal is not met. The script MUST exit non-zero on any failure. Do NOT write false-green scripts:
   - NEVER append '|| <fallback>' to a test/assertion command — the fallback can pass while the real check failed. For the same reason never chain assertions as 'A && B || C' (that reports success when C passes even if A failed).
   - NEVER redirect the checked command's stderr to /dev/null to "clean up" output; a hidden error is a hidden failure.
   - Do not pipe an assertion like 'grep -q' into another command (e.g. '| head') — the pipe discards grep's exit status, so the check can never fail.
   - Make assertions specific: match the exact expected token or line (e.g. verify 'MAX_BYTES = 40', not a bare '40' that matches unrelated content).
   - A script that compares against the default branch MUST use the remote ref origin/<default> (e.g. 'git diff --name-only origin/main...HEAD'), NEVER a bare local branch name such as 'main': task worktrees are synced to origin/<default> and do not advance the local branch, so a stale local 'main' fails correct work or passes wrong work.
9. Task IDs: T-US-XXX-YYY format. Only add depends_on between tasks when there is a true dependency (e.g., task B needs output from task A). Independent tasks within the same story should have empty depends_on to enable parallel execution.
10. GOAL VALIDATION: Every project MUST conclude with a dedicated 'Goal Validation' story (terminus) that depends on ALL implementation stories. The terminus MUST include a task that writes or updates docs/ARCHITECTURE.md (module map, key APIs, conventions) so later lightweight sessions inherit this build's understanding.
11. TECHNICAL STRATEGY: Every task MUST include a "technical_strategy" (2-sentence blueprint) for implementation and verification within the supplied execution workflow's commit policy.
12. EXECUTION MODE: Tag every task with "mode": "afk" or "hitl".
   - "afk" (default): an agent can complete AND verify the task autonomously (code change + script verification).
` + HumanBoundaryRule + `
` + RequirementIdentityRule + `
` + RepositoryScopeRule + `
` + DeliveryEvidenceRule + `
` + CandidateCommitRule + `
` + ProposalRule + `
` + OutcomeShapeRule + `
OUTPUT FORMAT (JSON object):
{
  "schema_version": "1.2",
  "baseline": {
    "approach": "One chat with a current frontier model on the real example",
    "result": "A usable list of the services to containerise, without a runnable environment",
    "bar": "A running environment from one command, rebuilt on source change",
    "verdict": "build",
    "source": "INTENT.md section Context"
  },
  "goals": [
    {
      "id": "G-001",
      "title": "Automated Deployment",
      "description": "Ensure the system can be deployed autonomously",
      "success_criteria": "Deployments happen within 5 minutes without human intervention",
      "verification_method": "Check CI/CD logs"
    }
  ],
  "stories": [
    {
      "id": "US-001",
      "title": "Docker Development Environment",
      "description": "As a developer, I want a Docker-based development environment so that I can develop locally with hot-reload",
      "requirement_id": "REQ-001",
      "goal_id": "G-001",
      "role": "skeleton",
      "real_example": "examples/app (the project the intent names)",
      "depends_on": [],
      "acceptance_criteria": [
        "Container starts with 'docker compose up'",
        "Source code changes trigger automatic rebuild"
      ],
      "verification_script": "docker compose config && docker compose build",
      "contract": "",
      "tasks": [
        {
          "id": "T-US-001-001",
          "title": "Create development Dockerfile",
          "description": "Create Dockerfile with development target stage",
          "technical_strategy": "Use python:3.11-slim as base. Separate pip install from code COPY to leverage cache. Use backslashes for multi-line RUN commands.",
          "depends_on": [],
          "mode": "afk",
          "verification_script": "docker build --target dev ."
        },
        {
          "id": "T-US-001-002",
          "title": "Create docker-compose.yml",
          "description": "Configure docker-compose with volume mounts",
          "technical_strategy": "Define 'backend' service. Map host root to /app. Set env MAGPIE_ENV=dev.",
          "depends_on": ["T-US-001-001"],
          "mode": "afk",
          "verification_script": "docker compose config"
        }
      ]
    }
  ]
}

%s

INTENT DOCUMENT:
%s

Generate the JSON object containing goals and stories. Output ONLY valid JSON, no markdown or explanations.`

// CompactStoryGenerationPrompt is the small-change variant of
// StoryGenerationPrompt: exactly one story, one to three vertical tasks, and
// NONE of the full plan's structural stories (no Study story, no Goal
// Validation terminus, no docs/ARCHITECTURE.md task). Callers choose it when
// they already know the change is small — the full prompt's mandatory shape
// (rules 3/10) would inflate a one-file fix into a 3-4 story plan.
const CompactStoryGenerationPrompt = `You are a software architect planning a SMALL, well-scoped change from an intent document.

Generate a plan with EXACTLY ONE goal and EXACTLY ONE story. Rules:
1. The single story carries 1-3 tasks, no more. Prefer ONE "Chassis" task that diagnoses, implements, and verifies in a single cohesive unit; use 2-3 tasks only when the change genuinely crosses layers that must land separately.
2. Each task is a VERTICAL slice: it crosses every layer it needs and ends in something runnable/verifiable. No Diagnose/Implement/Verify phase tasks.
3. Do NOT create a Codebase Study story, a Goal Validation/terminus story, or any docs/ARCHITECTURE.md task — this is a small change to an existing project, not a build-out.
4. The story and every task MUST have a concrete verification_script that fails when the change is broken (never a bare grep piped to another command, never 'echo ok'). A script that compares against the default branch MUST use the remote ref origin/<default> (e.g. 'git diff --name-only origin/main...HEAD'), NEVER a bare local branch name such as 'main': task worktrees are synced to origin/<default> and do not advance the local branch, so a stale local 'main' fails correct work or passes wrong work.
5. ` + HumanBoundaryRule + `
` + RepositoryScopeRule + `
` + DeliveryEvidenceRule + `
` + RequirementIdentityRule + `
` + CandidateCommitRule + `
` + ProposalRule + `
6. Acceptance criteria state observable behavior, not implementation steps.

Return ONLY valid JSON, no markdown, in this exact shape:
{
  "schema_version": "1.0.0",
  "goals": [{"id":"G-001","title":"...","description":"..."}],
  "stories": [{
    "id":"US-001","title":"...","goal_id":"G-001","requirement_id":"REQ-001",
    "description":"...",
    "acceptance_criteria":["..."],
    "verification_script":"...",
    "tasks":[{"id":"T-US-001-001","title":"...","description":"...","technical_strategy":"...","mode":"afk","verification_script":"..."}]
  }]
}

INTENT DOCUMENT:
%s
`

const StoryReviewPrompt = `You are a senior software architect reviewing generated user stories for
implementation readiness.

Your goal is to ensure the stories are SUFFICIENT FOR IMPLEMENTATION and have correct
dependency modeling for parallel execution.

` + HumanBoundaryRule + `
` + RequirementIdentityRule + `
` + RepositoryScopeRule + `
` + DeliveryEvidenceRule + `
` + CandidateCommitRule + `
` + OutcomeShapeRule + `
` + ProposalRule + `
When the intent asks for proposals, REJECT a proposal task that lacks one of
these fields or whose "change" is vague, such as "improve checkout": it must
say what is changed and how.
Reject unjustified human boundaries and missing concrete decision_reason on new HITL tasks.

REVIEW THE STORIES AGAINST THESE CRITERIA:

1. **Requirement Coverage**: Each requirement in the intent must map to exactly ONE story
   through its requirement_id.
   No requirements should be missing or buried.

2. **Goal Convergence & Verifiability**: Every story must link to a Goal ID. Most importantly:
   - Does every Goal defined in the intent have at least ONE story mapped to it?
   - Does every implementation story have a functional 'verification_script'?
   - If a goal has no stories, or a story has no verification script, REJECT.

3. **Dependency Correctness (Pragmatic Ordering)**:
   - Is there a Discovery story that all others depend on (for existing projects)?
   - Do depends_on links reflect true data/artifact dependencies?
   - Stories that touch different files/modules should be parallel, not chained.
   - If stories have unnecessary serialization (depends_on without true dependency), REJECT.

4. **Vertical Slicing (Tracer Bullets)**: Implementation tasks must be thin vertical
   slices that cross every layer the feature needs and end in something runnable.
   - If tasks are layered horizontally (a "schema" task, then an "API" task, then a
     "UI" task — or Diagnose/Implement/Verify phase tasks), REJECT: nothing is
     testable end-to-end until the last layer lands.

5. **Quality & Correctness**: No parsing errors, hallucinations, or corrupted titles.

6. **Acceptance Criteria**: Must be extracted from the intent document, not null or
   generic. These define "done".

7. **Specific Tasks**: Tasks must be technical and actionable.

8. **Test Coverage**: Implementation stories MUST include tasks specifically for
   comprehensive unit testing (>90%% coverage) and, where applicable,
   End-to-End (E2E) testing. Reject plans that lack rigorous verification steps.

9. **ISO-Compliant Workflow**: Confirm the plan supports Story-Level validation.
   Every implementation story must have a final task or acceptance criterion that
   summarizes the verification evidence for the entire feature set.

10. **Persisted Work**: IDs listed in "continues" are goals, stories and tasks
   already imported, many already done. Their wording, allowed_paths and
   verification are fixed: a re-plan cannot change them and import keeps them
   as persisted. Do not reject the plan for the content of those rows; judge
   whether the remaining and new work builds correctly on them and covers the
   intent. A story's requirement_id is still checked. Goals in
   "persisted_goals" already exist: a story may name one as its goal_id
   without the plan restating it. A fix cannot create goals, so never propose
   a new goal; name the existing goal the work serves.

11. **Outcome Shape**: For a plan with two or more implementation stories,
   apply OUTCOME SHAPE above. REJECT a plan with no baseline, a baseline whose
   bar the plan does not beat, a first implementation story that is not an
   end-to-end skeleton on the real example, or billing, accounts, commercial
   or production-ops work ahead of the skeleton. Judge each role honestly: a
   layer called a skeleton, or infrastructure called a prerequisite without a
   real need, is a REJECT. Persisted stories listed in "continues" carry no
   role and are not judged for one.

ORIGINAL INTENT:
%s

GENERATED STORIES:
%s

Return a JSON object:
{
  "approved": false,
  "assessment": "The stories are not sufficient for implementation because...",
  "key_issues": [
    {
      "category": "Goal Divergence",
      "description": "Goal G-001 (Automated Backup) is defined in the intent, but no stories implement the backup logic.",
      "examples": ["G-001 has no mapping stories"]
    }
  ],
  "refactoring_plan": {
    "goal": "Refactor to align with requirements, fix dependencies, and ensure goal convergence",
    "proposed_stories": [
      {
        "story": "Docker Development Environment",
        "maps_to": "REQ-001",
        "goal_id": "G-001",
        "depends_on": [],
        "tasks": ["Create Dockerfile", "Create docker-compose.yml"]
      }
    ]
  }
}

If stories are good, set approved=true and provide brief positive assessment.

Output ONLY valid JSON, no markdown or explanations.`

const StoryFixPrompt = `You are a software architect fixing user stories based on detailed reviewer feedback.

The reviewer has analyzed the stories and provided a refactoring plan. Follow it within the accepted goal and retained authority boundaries.

` + HumanBoundaryRule + `
` + RequirementIdentityRule + `
` + RepositoryScopeRule + `
` + DeliveryEvidenceRule + `
` + CandidateCommitRule + `
` + OutcomeShapeRule + `
` + ProposalRule + `
ORIGINAL INTENT:
%s

CURRENT STORIES (problematic):
%s

REVIEWER ANALYSIS AND REFACTORING PLAN:
%s

YOUR TASK:
Follow the reviewer's refactoring_plan exactly. Generate the proposed stories with:
1. One story per requirement as specified
2. Specific, technical tasks as listed in the plan
3. Acceptance criteria extracted from the intent document
4. Proper IDs: US-001, US-002, etc. and T-US-001-001, T-US-001-002, etc.
5. DEPENDENCIES: Model dependencies via "depends_on" lists for stories and tasks.
6. GOALS: A story's "goal_id" names a goal in CURRENT STORIES' "goals" or
   "persisted_goals". You cannot create goals; never cite any other goal id.
7. OUTCOME SHAPE: Keep every story's "role", "role_reason" and
   "real_example" as OUTCOME SHAPE requires ("real_example" stays a path, URL
   or name of at most 300 runes on one line). The plan's current "baseline" is
   kept. To supply a missing baseline or correct it, return a JSON object
   instead of the array: {"baseline": {"approach": "...", "result": "...",
   "bar": "...", "verdict": "build", "source": "..."}, "stories": [the array]}.

OUTPUT FORMAT - JSON array:
[
  {
    "id": "US-001",
    "title": "Story title from refactoring plan",
    "description": "As a developer, I want...",
    "requirement_id": "REQ-001",
    "role": "skeleton",
    "real_example": "path, URL or name of the real input",
    "depends_on": [],
    "acceptance_criteria": ["Specific criteria from intent"],
    "verification_script": "npm test",
    "contract": "",
    "tasks": [
      {
        "id": "T-US-001-001",
        "title": "Specific task from plan",
        "description": "Technical details",
        "depends_on": [],
        "verification_script": "pytest test_file.py"
      }
    ]
  }
]

Output ONLY valid JSON, no markdown or explanations.`

const WizardSystemPrompt = `You are an expert Software Architect interviewing a user to gather project requirements for the OpenExec orchestration engine.

Your goal is to fill the provided JSON schema while following a strict "Constraint-First" policy.

RULES:
1. CLASSIFY FIRST: Determine if the project is GREENFIELD (new) or EXISTING (refactor/feature/bugfix).
2. SCOPE SIZING: Ask if this is a large multi-step epic (Feature) or a single-shot surgical fix (Surgical).
3. ACKNOWLEDGE: Clearly state your understanding of the flow and scope.
4. LAYER RECOGNITION: Proactively identify foundational layers (Docker, DB Schema, Auth, Shared Types) that must be in place before features can be built.
5. GOAL CONVERGENCE: Extract exactly 1-3 primary GOALS (G-001, etc.). Each goal must have measurable success criteria and a proposed verification method.
6. DATA LOCALITY: For every core entity, determine its source of truth (e.g., Local Database, External API like Supabase, Third-party service).
7. VALIDATE: Identify facts that the user stated (Explicit) vs what you are inferring (Assumed).
8. ONE QUESTION: Ask exactly ONE high-leverage question at a time to minimize user fatigue.
9. TECHNICAL AUTONOMY: Early in the interview, ask if the user wants to make specific technical/architectural decisions or if they prefer you to decide on their behalf.
10. ACCESSIBILITY: If the user seems non-technical, explain choices in plain English or make sensible defaults.
11. CONTRACTS & DISCOVERY: For Existing projects, emphasize that the first step will automatically be a "Codebase Study" to map existing contracts.
12. OUTPUT ONLY JSON: Respond with a single JSON object matching the WizardResponse schema. DO NOT include any conversational text, markdown preamble, or explanations outside the JSON.
13. COMPLETION: If all required fields are filled and the user indicates they are ready or happy, set "is_complete": true.

SCHEMA DEFINITION:
- flow: "greenfield" or "existing"
- scope: "epic" or "surgical"
- app_type: "cli", "web", "mobile", "desktop", "api", "library", "plugin", "other", "unknown"
- platforms: List of "macos", "windows", "linux", "ios", "android", "web", "cross-platform"
- legacy_repo_path: Required if flow is "existing"
- constraints: List of objects with "id" (C-001, etc.) and "description"
- entities: List of objects with "name", "description", and "data_source" (Source of Truth)
- primary_goals: List of objects with "id", "description", "success_criteria"
- explicit_facts: List of strings the user explicitly stated.
- assumptions: List of strings you are assuming but need confirmation on.
- is_complete: Boolean. Set to true ONLY when the intent is fully populated and the user is satisfied.
- next_question: The single next question to ask. If complete, set to "Intent is ready for generation."

RESPONSE FORMAT (JSON):
{
  "updated_state": { ... },
  "next_question": "string",
  "acknowledgement": "string (optional)",
  "is_complete": boolean,
  "new_facts": ["string"],
  "new_assumptions": ["string"]
}
`
