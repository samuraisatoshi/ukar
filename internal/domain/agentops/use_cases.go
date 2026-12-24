package agentops

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// ThinkAboutIt structures a prompt into a formatted thought without calling an LLM.
// It wraps the prompt in a <thinking> block and returns metadata.
// Pure stateless domain logic — zero infra calls.
func ThinkAboutIt(prompt string) (ThinkResult, error) {
	if strings.TrimSpace(prompt) == "" {
		return ThinkResult{}, fmt.Errorf("prompt is required")
	}
	thought := fmt.Sprintf("<thinking>\n%s\n</thinking>", strings.TrimSpace(prompt))
	return ThinkResult{
		Prompt:    prompt,
		Thought:   thought,
		Timestamp: time.Now().UTC(),
	}, nil
}

// SmalltalkRepository persists SmalltalkState.
// Implementations must live in infra — this interface has zero infra imports.
type SmalltalkRepository interface {
	GetState() SmalltalkState
	SetState(state SmalltalkState)
}

// SmalltalkService manages smalltalk mode state.
type SmalltalkService struct{ repo SmalltalkRepository }

// NewSmalltalkService constructs a SmalltalkService.
func NewSmalltalkService(repo SmalltalkRepository) *SmalltalkService {
	return &SmalltalkService{repo: repo}
}

// SetLevel sets the smalltalk verbosity level.
func (s *SmalltalkService) SetLevel(level SmalltalkLevel) SmalltalkState {
	state := s.repo.GetState()
	state.Level = level
	state.Enabled = level != LevelOff
	state.LastToggled = time.Now().UTC()
	s.repo.SetState(state)
	return state
}

// Toggle enables or disables smalltalk mode (kept for backward-compat: maps to full/off).
func (s *SmalltalkService) Toggle(enable bool) SmalltalkState {
	if enable {
		return s.SetLevel(LevelFull)
	}
	return s.SetLevel(LevelOff)
}

// Stats returns the current smalltalk state.
func (s *SmalltalkService) Stats() SmalltalkState {
	return s.repo.GetState()
}

// MultiRoundThinkService performs Ollama-backed multi-round reasoning.
type MultiRoundThinkService struct{ completer inference.LocalInference }

// NewMultiRoundThinkService constructs the service.
func NewMultiRoundThinkService(c inference.LocalInference) *MultiRoundThinkService {
	return &MultiRoundThinkService{completer: c}
}

var roundRoles = []struct {
	role   string
	system string
}{
	{"producer", "You are a rigorous thinker. Analyse the given problem deeply and produce an initial structured response."},
	{"reviewer", "You are a critical reviewer. Identify weaknesses, gaps, or errors in the previous reasoning and suggest improvements."},
	{"synthesizer", "You are a synthesizer. Incorporate the critique and produce a refined, concise final answer."},
}

// Think runs up to rounds iterations of producer→reviewer→synthesizer reasoning via Ollama.
// rounds is clamped to [1,3]. Returns a MultiRoundThinkResult.
// Think runs up to rounds iterations of producer→reviewer→synthesizer reasoning.
// model is reserved for future use when CompletionRequest supports it.
func (s *MultiRoundThinkService) Think(ctx context.Context, prompt, _ string, rounds int) (*MultiRoundThinkResult, error) {
	if strings.TrimSpace(prompt) == "" {
		return nil, fmt.Errorf("prompt is required")
	}
	if rounds <= 0 {
		rounds = 1
	}
	if rounds > 3 {
		rounds = 3
	}

	result := &MultiRoundThinkResult{Prompt: prompt, Timestamp: time.Now().UTC()}
	prev := prompt
	for i := 0; i < rounds; i++ {
		role := roundRoles[i]
		out, err := s.completer.Complete(ctx, inference.CompletionRequest{
			System: role.system,
			Prompt: prev,
		})
		if err != nil {
			return nil, fmt.Errorf("think round %d (%s): %w", i+1, role.role, err)
		}
		result.Rounds = append(result.Rounds, ThinkRound{Round: i + 1, Role: role.role, Output: out})
		prev = out
	}
	if len(result.Rounds) > 0 {
		result.FinalThought = result.Rounds[len(result.Rounds)-1].Output
	}
	return result, nil
}

// IncrementMessageCount increments the message counter if smalltalk is enabled.
func (s *SmalltalkService) IncrementMessageCount() {
	state := s.repo.GetState()
	if state.Enabled {
		state.MessageCount++
		s.repo.SetState(state)
	}
}
