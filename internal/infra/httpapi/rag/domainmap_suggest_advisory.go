package raghttp

// domainmap_suggest_advisory.go — the AI-advisory refinement for
// domainmap.suggest-roots (CD-WEB-DOMAINMAP-WIZARD, advisory layer). Runs the
// LOCAL inference backend (Ollama) as a consultant over the DETERMINISTIC
// suggestions, returning annotations the user may accept or ignore. It never
// adds an applied root and never sees file bodies — only the suggestion paths
// and languages, which already left the host as a graph. If inference is
// absent or fails, the result reports advisory unavailable (an absent
// capability, not a masked error: the deterministic suggestions are the
// result).

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/inference"
)

const (
	advisoryTimeout  = 20 * time.Second
	advisoryMaxItems = 6
	advisoryModel    = "" // "" = backend default model
)

// buildRootAdvisory asks the local model to refine the deterministic
// suggestions. base confines any "add" path the model proposes.
func (h *DomainMapHandlers) buildRootAdvisory(r *http.Request, base string, sugs []domainmap.RootSuggestion) advisoryResult {
	if h.inference == nil {
		return advisoryResult{Available: false, Reason: "inferência local (Ollama) indisponível"}
	}
	if len(sugs) == 0 {
		return advisoryResult{Available: false, Reason: "nada a refinar: nenhuma sugestão determinística"}
	}

	prompt := buildAdvisoryPrompt(sugs)
	raw, err := h.runAdvisory(r.Context(), prompt)
	if err != nil {
		return advisoryResult{Available: false, Reason: "advisory indisponível: " + shortErr(err)}
	}
	items := parseAdvisoryItems(raw, base, sugs)
	return advisoryResult{Available: true, Items: items}
}

// runAdvisory calls the model with a hard timeout and a single short retry for
// a transient failure. Deterministic sampling (Temperature 0, pinned Seed) so
// the same project yields the same advice.
func (h *DomainMapHandlers) runAdvisory(ctx context.Context, prompt string) (string, error) {
	temp := 0.0
	seed := 7
	req := inference.CompletionRequest{
		System:      advisorySystemPrompt,
		Prompt:      prompt,
		MaxTokens:   512,
		Temperature: &temp,
		Seed:        &seed,
		Model:       advisoryModel,
	}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		cctx, cancel := context.WithTimeout(ctx, advisoryTimeout)
		out, err := h.inference.Complete(cctx, req)
		cancel()
		if err == nil {
			return out, nil
		}
		lastErr = err
	}
	return "", lastErr
}

const advisorySystemPrompt = `Você é um revisor de estrutura de projeto de software. Recebe uma lista de "roots" candidatos (diretório + linguagem) detectados deterministicamente num repositório. Sua tarefa é SUGERIR ajustes, nunca decidir. Responda APENAS com um array JSON (sem prosa), onde cada item é:
{"kind":"exclude"|"add"|"note","path":"<caminho relativo>","message":"<motivo curto em português>"}
Regras:
- "exclude": um candidato que provavelmente NÃO é código-fonte de produto (ex.: artefato de distribuição/empacotamento, exemplos, scaffolding). O path DEVE ser exatamente um dos candidatos recebidos.
- "add": um diretório de código que parece ter faltado. Use só se tiver forte evidência pelo nome/estrutura.
- "note": observação útil sem ação.
- No máximo 6 itens. Se não houver ajuste, responda [].`

// buildAdvisoryPrompt renders ONLY paths + languages (never file content).
func buildAdvisoryPrompt(sugs []domainmap.RootSuggestion) string {
	type lite struct {
		Path     string `json:"path"`
		Language string `json:"language"`
	}
	list := make([]lite, len(sugs))
	for i, s := range sugs {
		list[i] = lite{Path: s.Path, Language: s.Language}
	}
	b, _ := json.Marshal(list)
	return "Candidatos detectados:\n" + string(b) + "\n\nResponda com o array JSON de ajustes."
}

// parseAdvisoryItems extracts, validates and confines the model's JSON. Invalid
// items are dropped silently — the advisory is best-effort and must never
// surface a path the user could not safely act on.
func parseAdvisoryItems(raw, base string, sugs []domainmap.RootSuggestion) []advisoryItem {
	jsonText := extractJSONArray(raw)
	if jsonText == "" {
		return nil
	}
	var parsed []advisoryItem
	if err := json.Unmarshal([]byte(jsonText), &parsed); err != nil {
		return nil
	}
	sugPaths := make(map[string]bool, len(sugs))
	for _, s := range sugs {
		sugPaths[s.Path] = true
	}
	var out []advisoryItem
	for _, it := range parsed {
		if len(out) >= advisoryMaxItems {
			break
		}
		it.Path = strings.TrimSpace(it.Path)
		it.Message = strings.TrimSpace(it.Message)
		if it.Message == "" {
			continue
		}
		switch it.Kind {
		case "exclude", "note":
			if !sugPaths[it.Path] {
				continue // must reference an actual candidate
			}
		case "add":
			clean := confineAdvisoryAdd(base, it.Path)
			if clean == "" {
				continue
			}
			it.Path = clean
			it.Name = domainmap.SlugRootName(clean)
		default:
			continue
		}
		out = append(out, it)
	}
	return out
}

// confineAdvisoryAdd validates a model-proposed "add" path: it must be a
// workspace-relative path that resolves inside base. Returns the cleaned
// slash-relative path, or "" if unsafe.
func confineAdvisoryAdd(base, p string) string {
	p = strings.TrimSpace(p)
	if p == "" || p == "." || filepath.IsAbs(p) {
		return ""
	}
	abs := filepath.Join(base, filepath.FromSlash(p))
	if _, err := confineRoot(base, abs); err != nil {
		return ""
	}
	rel, err := filepath.Rel(base, abs)
	if err != nil || strings.HasPrefix(rel, "..") {
		return ""
	}
	return filepath.ToSlash(rel)
}

// extractJSONArray returns the first top-level [...] block from s, tolerating a
// model that wraps the array in prose or code fences.
func extractJSONArray(s string) string {
	start := strings.IndexByte(s, '[')
	end := strings.LastIndexByte(s, ']')
	if start < 0 || end < 0 || end < start {
		return ""
	}
	return s[start : end+1]
}

func shortErr(err error) string {
	m := err.Error()
	if len(m) > 120 {
		return m[:120]
	}
	return m
}
