package kanbanintel

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// groomSystem instructs the model to reason internally with the canonical
// meta-cognitive method (decompose → solve → verify → synthesize → reflect)
// and to self-report a confidence so the caller can reflect-and-retry low-
// confidence drafts. The reasoning itself is NOT emitted — only the dense spec.
const groomSystem = "You are generating a technical specification for a software engineering agent. " +
	"Target audience: LLM coding agents, not humans. " +
	"Reason internally with the meta-cognitive method before answering: " +
	"(1) decompose the card into sub-problems; " +
	"(2) solve each, scoring confidence 0.0-1.0; " +
	"(3) verify logic, facts, completeness, and bias; " +
	"(4) synthesize a weighted-confidence answer; " +
	"(5) if overall confidence <= 0.8, reflect on the weakest sub-problem and revise. " +
	"Do NOT output the reasoning steps, only the final spec. " +
	"If the input contains an ELICITED DECISIONS block, treat it as ground truth already " +
	"resolved by a human — formalize those decisions into the spec verbatim, never invent " +
	"or contradict an alternative for a topic that block already covers. " +
	"Rules: No markdown. No diagrams. No ASCII art. No headers. No bullet points. " +
	"Write dense plain text with inline labels separated by | " +
	"Format: PROBLEM: <text> | SOLUTION: <text> | BOUNDARIES: <text> | AC1: <text> | AC2: <text> | AC3: <text> | CONFIDENCE: <0.0-1.0> " +
	"Max 200 words total. Be concrete and actionable."

// KanbanIntelService provides Ollama-assisted kanban grooming utilities.
type KanbanIntelService struct {
	completer inference.LocalInference
}

// NewKanbanIntelService constructs the service with the provided completer.
func NewKanbanIntelService(c inference.LocalInference) *KanbanIntelService {
	return &KanbanIntelService{completer: c}
}

// AutoGroom generates a scope doc and suggested AC for a card via Ollama,
// applying the meta-cognitive reflect-and-retry loop. elicitedDecisions is an
// optional decision log (e.g. produced by the /grill-me-ukar skill) — when
// non-empty, the model formalizes those decisions instead of inventing its
// own for the topics they already cover (see groomSystem).
func (s *KanbanIntelService) AutoGroom(ctx context.Context, title, description, epicContext, model, elicitedDecisions string) (*AutoGroomResult, error) {
	prompt := fmt.Sprintf("Card: %s\nDescription: %s\nEpic context: %s\nGenerate spec.", title, description, epicContext)
	if elicitedDecisions != "" {
		prompt += "\n\nELICITED DECISIONS (already resolved by the human — formalize, do not invent alternatives for these topics):\n" + elicitedDecisions
	}
	res, err := s.groomWithReflection(ctx, prompt)
	if err != nil {
		return nil, fmt.Errorf("ollama auto-groom: %w", err)
	}
	return res, nil
}

// FastTrack generates a scope doc + AC for a new card in one shot.
func (s *KanbanIntelService) FastTrack(ctx context.Context, title, epicID, priority, model string) (*FastTrackResult, error) {
	prompt := fmt.Sprintf("New card: %s\nEpic: %s Priority: %s\nGenerate spec for a software agent.", title, epicID, priority)
	res, err := s.groomWithReflection(ctx, prompt)
	if err != nil {
		return nil, fmt.Errorf("ollama fast-track: %w", err)
	}
	return &FastTrackResult{ScopeDoc: res.ScopeDoc, AC: res.SuggestedAC}, nil
}

// BoardGc returns cards eligible for garbage collection. In dry_run mode it
// only reports candidates without modifying state.
func (s *KanbanIntelService) BoardGc(cardIDs []string, dryRun bool) *GcResult {
	// Without kanban DB access, report all provided IDs as candidates.
	candidates := make([]GcCandidate, 0, len(cardIDs))
	for _, id := range cardIDs {
		candidates = append(candidates, GcCandidate{
			CardID: id,
			Reason: "marked for gc by caller",
		})
	}
	return &GcResult{ToDiscard: candidates, Kept: []string{}, DryRun: dryRun}
}

// maxGroomAttempts bounds the meta-cognitive reflect loop in grooming.
const maxGroomAttempts = 2

// groomConfidenceThreshold: at or below this, the draft is reflected upon and retried.
const groomConfidenceThreshold = 0.8

// groomWithReflection runs the grooming completion applying the meta-cognitive
// method: the model self-scores confidence and, when confidence <= threshold,
// the weak draft is fed back with a reflect instruction and regenerated,
// bounded by maxGroomAttempts. The last draft is always returned.
func (s *KanbanIntelService) groomWithReflection(ctx context.Context, userPrompt string) (*AutoGroomResult, error) {
	prompt := userPrompt
	var last *AutoGroomResult
	for attempt := 1; attempt <= maxGroomAttempts; attempt++ {
		text, err := s.completer.Complete(ctx, inference.CompletionRequest{
			System: groomSystem,
			Prompt: prompt,
		})
		if err != nil {
			return nil, err
		}
		last = parseGroomOutput(text)
		if extractConfidence(text) > groomConfidenceThreshold {
			break
		}
		prompt = userPrompt + "\nThe previous draft scored low confidence. Reflect on the " +
			"weakest sub-problem, correct it, and regenerate with higher confidence:\n" + text
	}
	return last, nil
}

// parseGroomOutput extracts scope_doc and suggested AC items from Ollama output,
// stripping the trailing CONFIDENCE label from the stored scope doc.
func parseGroomOutput(text string) *AutoGroomResult {
	ac := extractAC(text)
	scope := text
	if idx := strings.Index(scope, "CONFIDENCE:"); idx >= 0 {
		scope = strings.TrimRight(strings.TrimSpace(scope[:idx]), " |")
	}
	return &AutoGroomResult{ScopeDoc: strings.TrimSpace(scope), SuggestedAC: ac}
}

// extractConfidence parses the model's self-reported CONFIDENCE (0.0-1.0).
// Missing or unparseable confidence defaults to 1.0 (no retry).
func extractConfidence(text string) float64 {
	idx := strings.Index(text, "CONFIDENCE:")
	if idx < 0 {
		return 1.0
	}
	rest := strings.TrimSpace(text[idx+len("CONFIDENCE:"):])
	if end := strings.IndexAny(rest, " |\n\t"); end > 0 {
		rest = rest[:end]
	}
	if v, err := strconv.ParseFloat(strings.TrimSpace(rest), 64); err == nil {
		return v
	}
	return 1.0
}

func extractAC(text string) []string {
	var items []string
	for _, label := range []string{"AC1:", "AC2:", "AC3:"} {
		idx := strings.Index(text, label)
		if idx < 0 {
			continue
		}
		rest := text[idx+len(label):]
		// AC ends at next label or end of string
		for _, end := range []string{"AC2:", "AC3:", "|"} {
			if i := strings.Index(rest, end); i >= 0 {
				rest = rest[:i]
				break
			}
		}
		if v := strings.TrimSpace(rest); v != "" {
			items = append(items, v)
		}
	}
	return items
}

const conflictSystem = "You are a sprint planning advisor. Determine if a new demand conflicts with the active sprint goal. " +
	"Reply with JSON only, no markdown, no extra text: " +
	`{"conflict_level":"none|minor|major","reason":"<text>","options":["<opt1>","<opt2>"]} ` +
	`conflict_level: "none"=demand aligns; "minor"=partial overlap, some refocus needed; "major"=orthogonal goal, replanning needed. ` +
	"options: 2-3 actionable suggestions."

// ConflictDetect uses LLM inference to detect whether a new demand conflicts
// with the active sprint goal. Returns ConflictLevel "none", "minor", or "major".
func (s *KanbanIntelService) ConflictDetect(ctx context.Context, sprintGoal, newDemand string) (*ConflictResult, error) {
	prompt := fmt.Sprintf("Sprint goal: %s\nNew demand: %s\nDetect conflict.", sprintGoal, newDemand)
	text, err := s.completer.Complete(ctx, inference.CompletionRequest{
		System: conflictSystem,
		Prompt: prompt,
	})
	if err != nil {
		return nil, fmt.Errorf("ollama conflict-detect: %w", err)
	}
	return parseConflictOutput(text), nil
}

func parseConflictOutput(text string) *ConflictResult {
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start >= 0 && end > start {
		var r ConflictResult
		if jsonErr := json.Unmarshal([]byte(text[start:end+1]), &r); jsonErr == nil {
			return &r
		}
	}
	return &ConflictResult{
		ConflictLevel: "unknown",
		Reason:        strings.TrimSpace(text),
		Options:       []string{"trigger sprint replan", "defer new demand to next sprint"},
	}
}

// GroomingVerdict is the meta-cognitive verification result for a groomed card:
// a weighted confidence (0.0-1.0) plus issues found across logic, facts,
// completeness, and bias.
type GroomingVerdict struct {
	Confidence float64  `json:"confidence"`
	Issues     []string `json:"issues"`
	// ParseFailed is true when the model response could not be parsed into a
	// verdict (a technical/transport failure), as opposed to a genuinely-scored
	// low confidence. A parse failure must NOT block the gate — it is surfaced
	// as advisory (CD-775). Not serialised to the wire.
	ParseFailed bool `json:"-"`
}

// Acceptable reports whether the verdict clears the confidence threshold.
func (v *GroomingVerdict) Acceptable() bool { return v.Confidence > groomConfidenceThreshold }

// Blocks reports whether this verdict should create a blocking
// grooming-confidence gate: only when the response was parsed AND its
// confidence is genuinely below the threshold. A parse/transport failure is not
// a low-confidence signal — it is surfaced as advisory, never a block (CD-775).
func (v *GroomingVerdict) Blocks() bool { return !v.ParseFailed && !v.Acceptable() }

const verifySystem = "You are a critical reviewer applying the meta-cognitive verify step to a groomed " +
	"software card specification. Check the spec and its acceptance criteria for logic errors, factual " +
	"mistakes, completeness gaps, and bias. Reply with JSON only, no markdown, no extra text: " +
	`{"confidence":<0.0-1.0>,"issues":["<issue>"]} ` +
	"confidence = weighted certainty the spec is logically sound, factual, complete and unbiased; " +
	"issues = concrete problems found (empty when none)."

// VerifyGrooming applies the meta-cognitive verify+reflect step to a groomed
// card: it scores confidence and, when confidence <= threshold, reflects once
// on the weakest issue before returning the final verdict (bounded retry).
func (s *KanbanIntelService) VerifyGrooming(ctx context.Context, title, description string, criteria []string) (*GroomingVerdict, error) {
	prompt := fmt.Sprintf("Card: %s\nSpec: %s\nAcceptance criteria: %s\nVerify.", title, description, strings.Join(criteria, " | "))
	var verdict *GroomingVerdict
	for attempt := 1; attempt <= maxGroomAttempts; attempt++ {
		text, err := s.completer.Complete(ctx, inference.CompletionRequest{System: verifySystem, Prompt: prompt})
		if err != nil {
			return nil, err
		}
		verdict = parseVerdict(text)
		if verdict.Acceptable() {
			break
		}
		prompt += "\nReflect on the weakest issue you found, re-examine the spec, and re-evaluate confidence:\n" + text
	}
	return verdict, nil
}

// parseVerdict extracts the JSON verdict. Unparseable output is flagged with
// ParseFailed (a technical failure) rather than masquerading as a genuine
// zero-confidence verdict, so the caller can surface it as advisory instead of
// blocking the gate (CD-775).
func parseVerdict(text string) *GroomingVerdict {
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start >= 0 && end > start {
		var v GroomingVerdict
		if err := json.Unmarshal([]byte(text[start:end+1]), &v); err == nil {
			return &v
		}
	}
	return &GroomingVerdict{Confidence: 0, ParseFailed: true, Issues: []string{"verdict unparseable: " + strings.TrimSpace(text)}}
}
