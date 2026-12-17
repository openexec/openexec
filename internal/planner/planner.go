package planner

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/openexec/openexec/internal/knowledge"
)

// Goal represents a project-level objective
type Goal struct {
	ID                 string `json:"id"`
	Title              string `json:"title"`
	Description        string `json:"description"`
	SuccessCriteria    string `json:"success_criteria"`
	VerificationMethod string `json:"verification_method"`
}

// Task execution modes. Mirrored by release.TaskModeAFK/TaskModeHITL.
const (
	TaskModeAFK  = "afk"  // agent can complete and verify autonomously (default)
	TaskModeHITL = "hitl" // requires a human in the loop; never auto-dispatched
)

// Task represents a technical unit of work within a story
type Task struct {
	ID                 string   `json:"id"`
	Title              string   `json:"title"`
	Description        string   `json:"description"`
	TechnicalStrategy  string   `json:"technical_strategy"`
	DependsOn          []string `json:"depends_on"`
	Mode               string   `json:"mode,omitempty"` // TaskModeAFK (default) or TaskModeHITL
	DecisionReason     string   `json:"decision_reason,omitempty"`
	DecisionRef        string   `json:"decision_ref,omitempty"`
	VerificationScript string   `json:"verification_script"`
	AllowedPaths       []string `json:"allowed_paths,omitempty"`
	// Proposal fields, filled when the intent asks for follow-up proposals
	// (ProposalRule, LintPlanProposals). The plan carries them; the release
	// backlog does not store them.
	Conditions []string `json:"conditions,omitempty"`
	Expected   string   `json:"expected,omitempty"`
	Actual     string   `json:"actual,omitempty"`
	Evidence   []string `json:"evidence,omitempty"`
	Repository string   `json:"repository,omitempty"`
	Target     string   `json:"target,omitempty"`
	Change     string   `json:"change,omitempty"`
	Verify     string   `json:"verify,omitempty"`
}

// Story represents a functional requirement mapped to a goal
type Story struct {
	ID                 string   `json:"id"`
	Title              string   `json:"title"`
	Description        string   `json:"description"`
	RequirementID      string   `json:"requirement_id"`
	GoalID             string   `json:"goal_id"`
	DependsOn          []string `json:"depends_on"`
	AcceptanceCriteria []string `json:"acceptance_criteria"`
	VerificationScript string   `json:"verification_script"`
	Contract           string   `json:"contract"`
	Tasks              []Task   `json:"tasks"`
	// Role and RoleReason are the story's place in the outcome shape
	// (LintOutcomeShape). The model declares them and the reviewer judges
	// them; nothing infers a role from a title.
	Role       string `json:"role,omitempty"`
	RoleReason string `json:"role_reason,omitempty"`
	// RealExample names the real input a skeleton runs on end to end: a path,
	// URL or name. It never holds the input itself.
	RealExample string `json:"real_example,omitempty"`
}

// Story roles of the outcome shape.
const (
	RoleStudy          = "study"
	RoleSkeleton       = "skeleton"
	RoleCore           = "core"
	RoleInfrastructure = "infrastructure"
	RolePrerequisite   = "prerequisite"
	RoleValidation     = "validation"
)

// Baseline is what the cheapest approach gives, recorded before a build is
// planned, and how the plan beats it. It records the planner's reading of the
// evidence in the intent; it is not proof that the result is useful.
type Baseline struct {
	Approach string `json:"approach"`
	Result   string `json:"result"`
	Bar      string `json:"bar"`
	Verdict  string `json:"verdict"`
	Source   string `json:"source"`
}

// Baseline verdicts.
const (
	VerdictBuild           = "build"
	VerdictBuildOnBaseline = "build_on_baseline"
	VerdictDoNotBuild      = "do_not_build"
)

// PlanSchemaVersion is the current version of the plan artifact schema. Every
// plan that generation or refinement returns carries it (parseResponse),
// whatever the model wrote; plans persisted earlier keep their own version.
const PlanSchemaVersion = "1.2"

// legacyPlanSchemaVersion is what Validate gives a plan that carries no
// version: this build's parser did not return it.
const legacyPlanSchemaVersion = "1.0.0"

// ProjectPlan is the complete output schema for story generation
type ProjectPlan struct {
	SchemaVersion string    `json:"schema_version"`
	Baseline      *Baseline `json:"baseline,omitempty"`
	Goals         []Goal    `json:"goals"`
	Stories       []Story   `json:"stories"`
	// Continues names the persisted goals, stories and tasks this plan lists
	// as they are (ContinueRetainedWork). Import leaves those rows alone.
	Continues []string `json:"continues,omitempty"`
	// PersistedGoals are the ledger's goals, for a reviewer or fixer to read
	// (promptPlan). They are not plan content.
	PersistedGoals []Goal `json:"-"`
}

// Validate checks that the plan has required fields and is well-formed.
// Returns an error if the plan is invalid.
func (p *ProjectPlan) Validate() error {
	if p == nil {
		return fmt.Errorf("plan is nil")
	}
	if p.SchemaVersion == "" {
		p.SchemaVersion = legacyPlanSchemaVersion
	}
	// Ensure at least one story or goal exists
	if len(p.Goals) == 0 && len(p.Stories) == 0 {
		return fmt.Errorf("plan must have at least one goal or story")
	}
	// Validate stories have required fields
	for i, story := range p.Stories {
		if story.ID == "" {
			return fmt.Errorf("story %d: missing ID", i)
		}
		if story.Title == "" {
			return fmt.Errorf("story %s: missing title", story.ID)
		}
	}
	return nil
}

// LLMProvider defines the interface for calling an AI model
type LLMProvider interface {
	Complete(ctx context.Context, prompt string) (string, error)
}

// Planner handles the conversion of intents into stories and tasks
type Planner struct {
	provider LLMProvider
}

func New(p LLMProvider) *Planner {
	return &Planner{provider: p}
}

// GeneratePlan takes intent content and optional PRD context to generate a project plan
func (p *Planner) GeneratePlan(ctx context.Context, intent string, prdContext map[string][]*knowledge.PRDRecord) (*ProjectPlan, error) {
	// 1. Prepare PRD block if available
	prdBlock := ""
	if len(prdContext) > 0 {
		data, _ := json.MarshalIndent(prdContext, "", "  ")
		prdBlock = fmt.Sprintf("STRUCTURED PRD CONTEXT (DCP):\n%s\n\nINSTRUCTION: Cross-reference the Personas and User Journeys above. Ensure generated stories specifically address the personas and follow the journey steps described.", string(data))
	}

	// 2. Format the generation prompt
	prompt := fmt.Sprintf(StoryGenerationPrompt, prdBlock, intent)

	// 3. Call LLM
	response, err := p.provider.Complete(ctx, prompt)
	if err != nil {
		return nil, fmt.Errorf("LLM completion failed: %w", err)
	}

	// 4. Parse JSON response
	return p.parseResponse(response)
}

// GenerateCompactPlan turns intent text into a single-story plan (1-3 tasks)
// using CompactStoryGenerationPrompt — no Study story, no terminus. For
// callers that have already sized the change as small; GeneratePlan remains
// the full-shape path.
func (p *Planner) GenerateCompactPlan(ctx context.Context, intent string) (*ProjectPlan, error) {
	response, err := p.provider.Complete(ctx, fmt.Sprintf(CompactStoryGenerationPrompt, intent))
	if err != nil {
		return nil, fmt.Errorf("LLM completion failed: %w", err)
	}
	return p.parseResponse(response)
}

func (p *Planner) parseResponse(response string) (*ProjectPlan, error) {
	// Extract JSON if it's wrapped in markdown blocks
	jsonText := response

	// Find the first occurrence of { or [
	start := strings.IndexAny(response, "{[")
	if start != -1 {
		char := response[start]
		var endChar string
		if char == '{' {
			endChar = "}"
		} else {
			endChar = "]"
		}

		end := strings.LastIndex(response, endChar)
		if end != -1 && end > start {
			jsonText = response[start : end+1]
		}
	}

	plan := &ProjectPlan{}
	var err error
	if strings.HasPrefix(strings.TrimSpace(jsonText), "[") {
		err = json.Unmarshal([]byte(jsonText), &plan.Stories)
	} else {
		err = json.Unmarshal([]byte(jsonText), plan)
	}
	if err != nil {
		return nil, &ResponseDecodeError{Diagnostic: err, Response: response}
	}
	if len(plan.Stories) == 0 {
		return nil, fmt.Errorf("failed to parse LLM response as JSON: no stories found\nResponse was: %s", response)
	}
	// This build wrote the plan, so it carries this build's schema. Taking the
	// model's version would let a plan skip the outcome-shape check by
	// omitting it or writing an older one.
	plan.SchemaVersion = PlanSchemaVersion
	return plan, nil
}

// ProcessWizardMessage handles one turn of the interactive interview
func (p *Planner) ProcessWizardMessage(ctx context.Context, message string, currentState string) (*WizardResponse, error) {
	prompt := fmt.Sprintf("%s\n\nCurrent Intent State:\n%s\n\nUser Message: %s", WizardSystemPrompt, currentState, message)

	response, err := p.provider.Complete(ctx, prompt)
	if err != nil {
		return nil, err
	}

	// Extract JSON
	jsonText := response
	if start := strings.Index(response, "{"); start != -1 {
		if end := strings.LastIndex(response, "}"); end != -1 && end > start {
			jsonText = response[start : end+1]
		}
	}

	resp := &WizardResponse{}
	if err := json.Unmarshal([]byte(jsonText), resp); err != nil {
		return nil, fmt.Errorf("failed to parse wizard response: %w", err)
	}

	// Auto-complete if state is ready
	if resp.UpdatedState.IsReady() {
		resp.IsComplete = true
	}

	return resp, nil
}

// RenderIntent generates the markdown document from the state
func (p *Planner) RenderIntent(ctx context.Context, state string) (string, error) {
	var intentState IntentState
	if err := json.Unmarshal([]byte(state), &intentState); err != nil {
		return "", err
	}
	return intentState.RenderIntentMD(), nil
}

// ResponseDecodeError retains both the concrete JSON diagnostic and the complete
// rejected output. No partially decoded plan may leave the parser.
type ResponseDecodeError struct {
	Diagnostic error
	Response   string
}

func (e *ResponseDecodeError) Error() string {
	return fmt.Sprintf("failed to parse LLM response as JSON: %v\nResponse was: %s", e.Diagnostic, e.Response)
}
func (e *ResponseDecodeError) Unwrap() error { return e.Diagnostic }
