package httpapi


import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	kbapp "github.com/samuraisatoshi/ukar/internal/app/kb"
)

// KBVocabPriorsLoader is the port for KB prior retrieval used by vocabulary middleware.
// Exported so main.go can thread kbGraphSearch from register_workspace.
type KBVocabPriorsLoader interface {
	SearchPriors(ctx context.Context, workspaceID, query string, threshold float64, limit int) ([]kbapp.KBPrior, error)
}


// VocabEntry tracks a discovered vocabulary term for a session.
type VocabEntry struct {
	Term         string
	Score        int // frequency in this session
	DiscoveredAt time.Time
}

// sessionVocab holds in-memory vocabulary state per session.
type sessionVocab struct {
	terms         map[string]VocabEntry
	toolCallCount int
	lastRequeryAt time.Time
	latestPriors  []kbapp.KBPrior
	mu            sync.Mutex
}

// VocabularyMiddleware intercepts rag_search and domainmap responses,
// extracts entity names into a per-session vocabulary, and triggers
// progressive re-queries when enough new terms accumulate (CD-933).
// vocabulary_set is purely in-memory — discarded on restart by design.
type VocabularyMiddleware struct {
	next        http.Handler
	kbSearcher  KBVocabPriorsLoader
	vocabs      sync.Map // sessionID → *sessionVocab
	workspaceID string
}

// NewVocabularyMiddleware wraps next with vocabulary tracking.
// kbs may be nil — vocabulary tracking still runs but re-query won't fire.
func NewVocabularyMiddleware(next http.Handler, kbs KBVocabPriorsLoader, workspaceID string) http.Handler {
	if next == nil {
		return next
	}
	return &VocabularyMiddleware{next: next, kbSearcher: kbs, workspaceID: workspaceID}
}



func (m *VocabularyMiddleware) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	sessionID := r.Header.Get("X-Ukar-Session-ID")

	// Only intercept rag_search and domainmap responses for authenticated sessions.
	if sessionID == "" || !isVocabTarget(path) {
		m.next.ServeHTTP(w, r)
		return
	}

	rec := &responseRecorder{ResponseWriter: w, buf: &bytes.Buffer{}, code: http.StatusOK}
	m.next.ServeHTTP(rec, r)

	body := rec.buf.Bytes()

	// Update vocabulary asynchronously — never blocks response.
	go m.processResponse(r.Context(), sessionID, body, path)

	// Inject vocabulary_priors into rag_search responses when a recent requery fired.
	if strings.Contains(path, "rag.search") && rec.code == http.StatusOK {
		if priors := m.getLatestPriors(sessionID); len(priors) > 0 {
			body = injectVocabPriors(body, priors)
		}
	}

	w.WriteHeader(rec.code)
	w.Write(body) //nolint:errcheck
}

func (m *VocabularyMiddleware) processResponse(ctx context.Context, sessionID string, body []byte, path string) {
	terms := extractTerms(body, path)
	if len(terms) == 0 {
		return
	}

	vs := m.getOrCreate(sessionID)
	vs.mu.Lock()
	vs.toolCallCount++
	newTerms := 0
	for _, t := range terms {
		if _, exists := vs.terms[t]; !exists {
			newTerms++
		}
		e := vs.terms[t]
		e.Term = t
		e.Score++
		if e.DiscoveredAt.IsZero() {
			e.DiscoveredAt = time.Now()
		}
		vs.terms[t] = e
	}
	should := newTerms >= 3 &&
		vs.toolCallCount%5 == 0 &&
		time.Since(vs.lastRequeryAt) > 3*time.Minute
	var query string
	if should {
		query = buildVocabQuery(vs.terms)
		vs.lastRequeryAt = time.Now()
	}
	vs.mu.Unlock()

	if query == "" {
		return
	}

	// Async KB search with 200ms timeout.
	tctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	priors, err := m.kbSearcher.SearchPriors(tctx, m.workspaceID, query, 0.65, 3)
	if err != nil || len(priors) == 0 {
		return
	}

	vs.mu.Lock()
	vs.latestPriors = priors
	vs.mu.Unlock()
}

func (m *VocabularyMiddleware) getOrCreate(sessionID string) *sessionVocab {
	v, _ := m.vocabs.LoadOrStore(sessionID, &sessionVocab{
		terms: make(map[string]VocabEntry),
	})
	return v.(*sessionVocab)
}

func (m *VocabularyMiddleware) getLatestPriors(sessionID string) []kbapp.KBPrior {
	if v, ok := m.vocabs.Load(sessionID); ok {
		vs := v.(*sessionVocab)
		vs.mu.Lock()
		p := vs.latestPriors
		vs.latestPriors = nil // consume once
		vs.mu.Unlock()
		return p
	}
	return nil
}

var fqnRe = regexp.MustCompile(`[A-Z][a-zA-Z0-9]{2,}(?:\.[A-Z][a-zA-Z0-9]{2,})*`)

func extractTerms(body []byte, path string) []string {
	if len(body) == 0 {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil
	}
	text, _ := json.Marshal(payload)
	matches := fqnRe.FindAllString(string(text), 50)
	seen := make(map[string]bool)
	var out []string
	for _, m := range matches {
		if !seen[m] && len(m) >= 4 {
			seen[m] = true
			out = append(out, m)
		}
		if len(out) == 15 {
			break
		}
	}
	return out
}

func buildVocabQuery(terms map[string]VocabEntry) string {
	type scored struct{ term string; score int }
	var ranked []scored
	for _, e := range terms {
		ranked = append(ranked, scored{e.Term, e.Score})
	}
	// Sort descending by score (simple selection of top 5).
	for i := 0; i < len(ranked) && i < 5; i++ {
		for j := i + 1; j < len(ranked); j++ {
			if ranked[j].score > ranked[i].score {
				ranked[i], ranked[j] = ranked[j], ranked[i]
			}
		}
	}
	var parts []string
	for i := 0; i < len(ranked) && i < 5; i++ {
		parts = append(parts, ranked[i].term)
	}
	return strings.Join(parts, " ")
}

func isVocabTarget(path string) bool {
	return strings.Contains(path, "rag.search") ||
		strings.Contains(path, "domainmap.where-is") ||
		strings.Contains(path, "domainmap.query") ||
		strings.Contains(path, "domainmap.entity-list")
}

func injectVocabPriors(body []byte, priors []kbapp.KBPrior) []byte {
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		return body
	}
	payload["vocabulary_priors"] = priors
	out, err := json.Marshal(payload)
	if err != nil {
		return body
	}
	return out
}

