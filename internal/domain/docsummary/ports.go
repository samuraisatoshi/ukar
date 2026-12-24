package docsummary

import (
	"context"
	"errors"
)

// Errors that adapters and the application share, so that a caller can tell the causes apart with errors.Is.
var (
	ErrSensitiveSource = errors.New("docsummary: the source is a sensitive file")
	ErrEgressDenied    = errors.New("docsummary: the model is not allowed by the egress policy")
	ErrModelFailed     = errors.New("docsummary: the model call failed")
	ErrSourceNotFound  = errors.New("docsummary: the source was not found")
	// ErrOutsideWorkspace means that the path jail refused a path outside the workspace roots.
	ErrOutsideWorkspace = errors.New("docsummary: the path is outside the workspace roots")
)

// The ports. Each one is small (at most 3 methods): the application depends on them and never on an adapter.
// A port mentions no HTTP, no Ollama and no file system type.

// SourceReader resolves a path or a ref to a Source. An unknown target wraps ErrSourceNotFound.
type SourceReader interface {
	Read(ctx context.Context, target string) (Source, error)
}

// SectionExtractor finds the sections of one kind of source.
type SectionExtractor interface {
	Supports(kind SourceKind) bool
	Extract(text string) ([]Section, error)
}

// ModelRequest is one call to the model. The application sets the temperature and the seed.
type ModelRequest struct {
	model       string
	system      string
	prompt      string
	maxTokens   int
	temperature float64
	seed        int
	topP        float64
	topK        int
}

// Limits of a model request.
const (
	MaxModelTokens      = 4096
	MaxModelTemperature = 2.0
)

// NewModelRequest checks the parts of a request.
func NewModelRequest(model, system, prompt string, maxTokens int, temperature float64, seed int) (ModelRequest, error) {
	switch {
	case model == "":
		return ModelRequest{}, invalid("model request has no model")
	case prompt == "":
		return ModelRequest{}, invalid("model request has no prompt")
	case maxTokens < 1 || maxTokens > MaxModelTokens:
		return ModelRequest{}, invalid("model request max tokens %d is outside 1 to %d", maxTokens, MaxModelTokens)
	case temperature < 0 || temperature > MaxModelTemperature:
		return ModelRequest{}, invalid("model request temperature %v is outside 0 to %v", temperature, MaxModelTemperature)
	}
	return ModelRequest{model: model, system: system, prompt: prompt, maxTokens: maxTokens, temperature: temperature, seed: seed}, nil
}

func (r ModelRequest) Model() string        { return r.model }
func (r ModelRequest) System() string       { return r.system }
func (r ModelRequest) Prompt() string       { return r.prompt }
func (r ModelRequest) MaxTokens() int       { return r.maxTokens }
func (r ModelRequest) Temperature() float64 { return r.temperature }
func (r ModelRequest) Seed() int            { return r.seed }

// TopP is the nucleus limit and TopK the pool size of the sampling. Zero means that the request does not set it.
func (r ModelRequest) TopP() float64 { return r.topP }
func (r ModelRequest) TopK() int     { return r.topK }

// MaxModelTopK is the largest pool size of a model request.
const MaxModelTopK = 1000

// WithSampling returns a copy of the request with a nucleus limit and a pool size.
// A request without it leaves the choice to the backend. topP is above 0 and at most 1, and topK is at least 1.
func (r ModelRequest) WithSampling(topP float64, topK int) (ModelRequest, error) {
	if topP <= 0 || topP > 1 {
		return ModelRequest{}, invalid("model request top_p %v is outside 0 to 1", topP)
	}
	if topK < 1 || topK > MaxModelTopK {
		return ModelRequest{}, invalid("model request top_k %d is outside 1 to %d", topK, MaxModelTopK)
	}
	r.topP, r.topK = topP, topK
	return r, nil
}

// SummaryModel generates text. Name is the default model. A failure wraps ErrModelFailed and names the model and the cause.
type SummaryModel interface {
	Generate(ctx context.Context, req ModelRequest) (string, error)
	Name() string
}

// CacheKey identifies an answer: the sha256 of the inputs that define it. The application derives it.
type CacheKey struct{ hex string }

// NewCacheKey checks a key as 64 lower case hex characters.
func NewCacheKey(h string) (CacheKey, error) {
	sh, err := NewSourceHash(h)
	if err != nil {
		return CacheKey{}, invalid("cache key: %v", err)
	}
	return CacheKey{hex: sh.String()}, nil
}

func (k CacheKey) String() string { return k.hex }

// SummaryCache stores answers. A read error is an error, never a silent miss.
type SummaryCache interface {
	Get(ctx context.Context, key CacheKey) (Summary, bool, error)
	Put(ctx context.Context, key CacheKey, s Summary) error
}

// StyleReport is the result of the STE check of a text: how many sentences break the rule, and the first of them.
type StyleReport struct {
	Violations int
	Examples   []string
}

// OK reports whether the text follows the rule.
func (r StyleReport) OK() bool { return r.Violations == 0 }

// StyleChecker checks a text against the STE rule. The adapter wraps the shared lint (an anti-corruption layer).
type StyleChecker interface {
	Check(text string) StyleReport
}

// SensitiveMatcher says whether a path is a sensitive file, and which rule says so.
type SensitiveMatcher interface {
	Match(path string) (rule string, sensitive bool)
}

// SecretMasker replaces credentials in a text with [MASKED].
type SecretMasker interface {
	Mask(text string) string
}

// EgressPolicy decides whether a model may run. Local is the default. A cloud model with a denied policy wraps ErrEgressDenied.
type EgressPolicy interface {
	Allow(model string) error
}
