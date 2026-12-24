package magnitude

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

// LocalInference implements inference.LocalInference via Magnitude's
// OpenAI-compatible POST /chat/completions endpoint.
type LocalInference struct {
	client          *Client
	model           string
	reasoningEffort string
}

var _ inference.LocalInference = (*LocalInference)(nil)

// NewLocalInference reads $MAGNITUDE_SIMPLE_MODEL, then $MAGNITUDE_MODEL, and
// optional $MAGNITUDE_SIMPLE_REASONING_EFFORT / $MAGNITUDE_REASONING_EFFORT.
func NewLocalInference(client *Client) *LocalInference {
	model := firstEnv("MAGNITUDE_SIMPLE_MODEL", "MAGNITUDE_MODEL")
	effort := strings.ToLower(firstEnv("MAGNITUDE_SIMPLE_REASONING_EFFORT", "MAGNITUDE_REASONING_EFFORT"))
	return &LocalInference{client: client, model: model, reasoningEffort: effort}
}

// NewReasoningInference reads $MAGNITUDE_REASONING_MODEL, then $MAGNITUDE_MODEL,
// and optional $MAGNITUDE_REASONING_EFFORT.
func NewReasoningInference(client *Client) *LocalInference {
	model := firstEnv("MAGNITUDE_REASONING_MODEL", "MAGNITUDE_MODEL")
	effort := strings.ToLower(firstEnv("MAGNITUDE_REASONING_EFFORT"))
	return &LocalInference{client: client, model: model, reasoningEffort: effort}
}

// NewLocalInferenceForModel pins LocalInference to an explicit model ID and
// reads optional $MAGNITUDE_REASONING_EFFORT.
func NewLocalInferenceForModel(client *Client, model string) *LocalInference {
	effort := strings.ToLower(firstEnv("MAGNITUDE_REASONING_EFFORT"))
	return &LocalInference{client: client, model: strings.TrimSpace(model), reasoningEffort: effort}
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatCompletionRequest struct {
	Model           string        `json:"model"`
	Messages        []chatMessage `json:"messages"`
	MaxTokens       int           `json:"max_tokens,omitempty"`
	Temperature     *float64      `json:"temperature,omitempty"`
	TopP            *float64      `json:"top_p,omitempty"`
	Seed            *int          `json:"seed,omitempty"`
	ReasoningEffort string        `json:"reasoning_effort,omitempty"`
}

type chatCompletionResponse struct {
	Choices []struct {
		Message struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"message"`
	} `json:"choices"`
}

// Complete sends a chat completion request to Magnitude.
// Model resolution order: req.Model -> configured model -> first loaded model from GET /models.
func (l *LocalInference) Complete(ctx context.Context, req inference.CompletionRequest) (string, error) {
	if strings.TrimSpace(req.Prompt) == "" {
		return "", inference.ErrEmptyInput
	}
	model, err := l.resolveModel(ctx, req.Model)
	if err != nil {
		return "", err
	}

	msgs := make([]chatMessage, 0, 2)
	if sys := strings.TrimSpace(req.System); sys != "" {
		msgs = append(msgs, chatMessage{Role: "system", Content: sys})
	}
	msgs = append(msgs, chatMessage{Role: "user", Content: req.Prompt})

	payload := chatCompletionRequest{
		Model:           model,
		Messages:        msgs,
		MaxTokens:       req.MaxTokens,
		Temperature:     req.Temperature,
		TopP:            req.TopP,
		Seed:            req.Seed,
		ReasoningEffort: l.reasoningEffort,
	}

	var out chatCompletionResponse
	if err := l.client.postJSON(ctx, "/chat/completions", payload, &out); err != nil {
		return "", err
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("magnitude: empty choices for model %s", model)
	}
	msg := out.Choices[0].Message
	if msg.Content != "" {
		return msg.Content, nil
	}
	if msg.ReasoningContent != "" {
		return msg.ReasoningContent, nil
	}
	return "", fmt.Errorf("magnitude: empty completion content for model %s", model)
}

func (l *LocalInference) resolveModel(ctx context.Context, override string) (string, error) {
	if m := strings.TrimSpace(override); m != "" {
		return m, nil
	}
	if m := strings.TrimSpace(l.model); m != "" {
		return m, nil
	}
	models, err := l.client.ListModels(ctx)
	if err == nil && len(models) > 0 {
		return models[0], nil
	}
	return "", errors.New("magnitude: no model configured or loaded; set MAGNITUDE_MODEL or load a model in Magnitude")
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}
