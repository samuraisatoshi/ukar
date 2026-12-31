package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	ragapp "github.com/samuraisatoshi/ukar/internal/app/rag"
	domainext "github.com/samuraisatoshi/ukar/internal/domain/extplugin"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	infraext "github.com/samuraisatoshi/ukar/internal/infra/extplugin"
)

const (
	mansQueueCapacity  = 128
	mansMutationBudget = 2 * time.Second
	mansDrainBudget    = 3 * time.Second
	mansMaxAntigens    = 8
)

// mansStateStore persists episode and antigen correlations fail-open outside RAM.
type mansStateStore interface {
	SaveEpisode(ctx context.Context, workspaceID, scopeKey, topic string, episodeID int64) error
	LatestEpisode(ctx context.Context, workspaceID, scopeKey string) (int64, error)
	RecordAntigen(ctx context.Context, workspaceID, cardID, topic, antigenID string) error
	ListOpenAntigens(ctx context.Context, workspaceID, cardID string) ([]string, error)
	MarkAntigenResolved(ctx context.Context, workspaceID, cardID, antigenID string) error
}

// mansRuntime owns the optional mans.ukar.memory v1.0 adapter and a single FIFO
// background worker for non-blocking, fail-open episodic memory mutations.
type mansRuntime struct {
	port      domainext.EpisodicMemoryPort
	v15       domainext.EpisodicMemoryV15Port
	state     mansStateStore
	logger    *slog.Logger
	queue     chan func(context.Context)
	stopCh    chan struct{}
	doneCh    chan struct{}
	closeOnce sync.Once

	mu          sync.Mutex
	lastEpisode map[string]int64
	antigens    map[string][]string
}

var _ ragapp.PackEpisodicReader = (*mansRuntime)(nil)

// episodicPackReader avoids passing a typed nil *mansRuntime into an interface port.
func (d coreDeps) episodicPackReader() ragapp.PackEpisodicReader {
	if d.mans == nil {
		return nil
	}
	return d.mans
}

// buildMansRuntime activates MANS only when UKAR_EPISODIC_MEMORY_PLUGIN=mans.
// Returns nil (no-op, zero overhead) when disabled.
func buildMansRuntime(logger *slog.Logger) *mansRuntime {
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("UKAR_EPISODIC_MEMORY_PLUGIN")), "mans") {
		return nil
	}
	timeoutMS := domainext.DefaultEpisodicRecallTimeoutMS
	if raw := strings.TrimSpace(os.Getenv("UKAR_MANS_RECALL_TIMEOUT_MS")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			timeoutMS = parsed
		}
	}
	cfg := infraext.MansMemoryConfig{
		MCPCmd:        strings.TrimSpace(os.Getenv("UKAR_MANS_MCP_CMD")),
		UnixSocket:    strings.TrimSpace(os.Getenv("UKAR_MANS_UNIX_SOCK")),
		HTTPURL:       strings.TrimSpace(os.Getenv("UKAR_MANS_HTTP_URL")),
		AuthToken:     strings.TrimSpace(os.Getenv("MANS_MCP_AUTH_TOKEN")),
		AuthTokenFile: strings.TrimSpace(os.Getenv("MANS_MCP_AUTH_TOKEN_FILE")),
		RecallTimeout: time.Duration(timeoutMS) * time.Millisecond,
	}
	transport := "http"
	switch {
	case cfg.MCPCmd != "":
		transport = "stdio"
	case cfg.UnixSocket != "":
		transport = "unix"
	case cfg.HTTPURL == "":
		cfg.HTTPURL = "http://127.0.0.1:8788"
	}
	if logger != nil {
		logger.Info("mans episodic memory sidecar enabled",
			"transport", transport,
			"recall_timeout_ms", timeoutMS,
		)
	}
	return newMansRuntime(infraext.NewMansMemoryAdapter(cfg), logger)
}

func newMansRuntime(port domainext.EpisodicMemoryPort, logger *slog.Logger) *mansRuntime {
	if port == nil {
		return nil
	}
	v15, _ := port.(domainext.EpisodicMemoryV15Port)
	r := &mansRuntime{
		port:        port,
		v15:         v15,
		logger:      logger,
		queue:       make(chan func(context.Context), mansQueueCapacity),
		stopCh:      make(chan struct{}),
		doneCh:      make(chan struct{}),
		lastEpisode: make(map[string]int64),
		antigens:    make(map[string][]string),
	}
	go r.worker()
	return r
}

// WithStateStore attaches an optional durable correlation store (nil-safe on receiver).
func (r *mansRuntime) WithStateStore(store mansStateStore) *mansRuntime {
	if r == nil {
		return nil
	}
	r.state = store
	return r
}

func (r *mansRuntime) worker() {
	defer close(r.doneCh)
	for {
		select {
		case fn := <-r.queue:
			r.runJob(fn)
		case <-r.stopCh:
			drainCtx, cancel := context.WithTimeout(context.Background(), mansDrainBudget)
			defer cancel()
			for {
				select {
				case fn := <-r.queue:
					fn(drainCtx)
				default:
					return
				}
			}
		}
	}
}

func (r *mansRuntime) runJob(fn func(context.Context)) {
	ctx, cancel := context.WithTimeout(context.Background(), mansMutationBudget)
	defer cancel()
	fn(ctx)
}

func (r *mansRuntime) enqueue(op string, fn func(context.Context)) {
	if r == nil {
		return
	}
	select {
	case <-r.stopCh:
		return
	default:
	}
	select {
	case <-r.stopCh:
	case r.queue <- fn:
	default:
		if r.logger != nil {
			r.logger.Warn("mans async queue full; dropping mutation", "op", op)
		}
	}
}

// Close drains pending async mutations (bounded) and closes the MANS transport.
func (r *mansRuntime) Close() error {
	if r == nil {
		return nil
	}
	var closeErr error
	r.closeOnce.Do(func() {
		close(r.stopCh)
		<-r.doneCh
		closeErr = r.port.Close()
	})
	return closeErr
}

var _ ragapp.PackEpisodicRichReader = (*mansRuntime)(nil)

// LoadEpisodicPackItems implements ragapp.PackEpisodicReader for context_pack.
func (r *mansRuntime) LoadEpisodicPackItems(ctx context.Context, workspaceID, query string, maxTokens int) ([]domrag.PackItem, error) {
	items, _, err := r.LoadEpisodicPackRich(ctx, ragapp.EpisodicPackQuery{
		WorkspaceID: workspaceID,
		Query:       query,
		MaxTokens:   maxTokens,
	})
	return items, err
}

// LoadEpisodicPackRich implements ragapp.PackEpisodicRichReader supporting canonical topics,
// explicit read-only peer consultations, and optional risk prechecks.
func (r *mansRuntime) LoadEpisodicPackRich(ctx context.Context, pq ragapp.EpisodicPackQuery) ([]domrag.PackItem, *domrag.PackPrecheck, error) {
	if r == nil {
		return nil, nil, nil
	}
	ws := mansSlug(pq.WorkspaceID)
	q := mansTrunc(pq.Query, 255)
	topic := ""
	if strings.TrimSpace(pq.Topic) != "" {
		topic = domainext.CanonicalTopic(pq.Topic)
	}
	var consult []string
	for _, p := range pq.Consult {
		if len(consult) >= domainext.MaxEpisodicConsultPeers {
			break
		}
		if slug := mansSlug(p); slug != "" && slug != ws {
			consult = append(consult, slug)
		}
	}
	if ws == "" || (q == "" && topic == "" && len(consult) == 0) {
		return nil, nil, nil
	}
	maxBytes := pq.MaxTokens * 4
	if maxBytes < domainext.MinEpisodicRecallBytes {
		maxBytes = domainext.MinEpisodicRecallBytes
	}
	if maxBytes > domainext.MaxEpisodicRecallBytes {
		maxBytes = domainext.MaxEpisodicRecallBytes
	}
	resp, err := r.port.EpisodeRecall(ctx, domainext.EpisodeRecallRequest{
		CorrelationID:   mansID("recall-" + mansShortHash(ws, topic, q, strconv.FormatInt(time.Now().UnixNano(), 10))),
		Workspace:       ws,
		Consult:         consult,
		EpistemicGrade:  domainext.GradeObservedFact,
		Topic:           topic,
		Query:           q,
		MaxHits:         8,
		MaxBytes:        maxBytes,
		IncludeAntigens: true,
		IncludeResident: true,
	})
	if err != nil {
		return nil, nil, err
	}
	if len(resp.Episodes) > 0 && resp.Episodes[0].EpisodeID > 0 {
		r.rememberEpisodeIfUnset(ws, resp.Episodes[0].EpisodeID)
	}
	var precheck *domrag.PackPrecheck
	if pq.IncludePrecheck && r.v15 != nil {
		pcTopic := mansFirstNonEmpty(topic, domainext.CanonicalTopic(q))
		if pc, pcErr := r.v15.Precheck(ctx, domainext.PrecheckRequest{
			Workspace: ws,
			Topic:     pcTopic,
			Action:    q,
		}); pcErr == nil && pc.OK {
			var ags []string
			for _, ag := range pc.Antigens {
				ags = append(ags, mansFirstNonEmpty(ag.Summary, ag.ID))
			}
			precheck = &domrag.PackPrecheck{
				Verdict:    pc.Verdict,
				RiskBP:     pc.RiskBP,
				JEPALoaded: pc.JEPALoaded,
				Antigens:   ags,
				Source:     pc.Source,
			}
		}
	}
	return mapRecallToPackItems(ws, resp), precheck, nil
}

func mapRecallToPackItems(ws string, resp domainext.EpisodeRecallResponse) []domrag.PackItem {
	out := make([]domrag.PackItem, 0, len(resp.AntiPatterns)+len(resp.LymphaticMarkers)+len(resp.PeerConsultations)+len(resp.Episodes)+1)
	for i, ap := range resp.AntiPatterns {
		body := mansFirstNonEmpty(ap.FailedAttempt, ap.Summary, ap.Note, ap.Lesson)
		if body == "" {
			continue
		}
		if ap.WorkingSolution != "" {
			body += " -> fix: " + ap.WorkingSolution
		}
		out = append(out, domrag.PackItem{
			ID:          fmt.Sprintf("mans:antipattern:%d:%d", ap.EpisodeID, i),
			Category:    "episodic_antipattern",
			Title:       mansFirstNonEmpty(ap.Topic, "Avoid anti-pattern"),
			Content:     body,
			EvidenceRef: fmt.Sprintf("mans:antipattern:%s:%d", ws, ap.EpisodeID),
			Priority:    70,
		})
	}
	for _, m := range resp.LymphaticMarkers {
		if strings.EqualFold(strings.TrimSpace(m.Status), "resolved") {
			continue
		}
		id := mansFirstNonEmpty(m.AntigenID, m.ID)
		body := mansFirstNonEmpty(m.Summary, m.SolutionSummary, m.Specialty, id)
		if body == "" {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(m.Kind), "POSITIVE_PATTERN") {
			out = append(out, domrag.PackItem{
				ID:          "mans:pattern:" + id,
				Category:    "episodic_lesson",
				Title:       "Validated pattern " + id,
				Content:     body,
				EvidenceRef: "mans:pattern:" + id,
				Priority:    62,
			})
			continue
		}
		out = append(out, domrag.PackItem{
			ID:          "mans:antigen:" + id,
			Category:    "episodic_antipattern",
			Title:       "Active antigen " + id,
			Content:     body,
			EvidenceRef: "mans:antigen:" + id,
			Priority:    72,
		})
	}
	if block := strings.TrimSpace(resp.ResidentBlock); block != "" {
		out = append(out, domrag.PackItem{
			ID:          "mans:resident:" + ws,
			Category:    "episodic_resident",
			Title:       "Consolidated episodic memory",
			Content:     block,
			EvidenceRef: "mans:resident:" + ws,
			Priority:    65,
		})
	}
	for i, ep := range resp.Episodes {
		body := mansFirstNonEmpty(ep.WorkingSolution, ep.Lesson, ep.Summary, ep.Note)
		if body == "" {
			continue
		}
		out = append(out, domrag.PackItem{
			ID:          fmt.Sprintf("mans:episode:%d:%d", ep.EpisodeID, i),
			Category:    "episodic_lesson",
			Title:       mansFirstNonEmpty(ep.Topic, "Prior episode"),
			Content:     body,
			EvidenceRef: fmt.Sprintf("mans:episode:%s:%d", ws, ep.EpisodeID),
			Priority:    58,
		})
	}
	for i, pc := range resp.PeerConsultations {
		body := mansFirstNonEmpty(pc.Summary, pc.Note, pc.Topic)
		if body == "" {
			continue
		}
		peerWS := mansFirstNonEmpty(pc.Workspace, "peer")
		out = append(out, domrag.PackItem{
			ID:          fmt.Sprintf("mans:peer:%s:%d:%d", peerWS, pc.EpisodeID, i),
			Category:    "episodic_peer",
			Title:       mansFirstNonEmpty(pc.Topic, "Peer lesson from "+peerWS),
			Content:     body,
			EvidenceRef: fmt.Sprintf("mans:peer:%s:%d", peerWS, pc.EpisodeID),
			Priority:    60,
		})
	}
	return out
}

func (r *mansRuntime) rememberEpisode(ws string, id int64) {
	if id < 1 {
		return
	}
	r.mu.Lock()
	r.lastEpisode[ws] = id
	r.mu.Unlock()
}

func (r *mansRuntime) rememberEpisodeIfUnset(ws string, id int64) {
	if id < 1 {
		return
	}
	r.mu.Lock()
	if r.lastEpisode[ws] < 1 {
		r.lastEpisode[ws] = id
	}
	r.mu.Unlock()
}

func (r *mansRuntime) currentEpisode(ws string) int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lastEpisode[ws]
}

func (r *mansRuntime) rememberAntigen(ws, cardID, antigenID string) {
	key := ws + ":" + cardID
	r.mu.Lock()
	defer r.mu.Unlock()
	list := r.antigens[key]
	for _, existing := range list {
		if existing == antigenID {
			return
		}
	}
	if len(list) >= mansMaxAntigens {
		list = list[1:]
	}
	r.antigens[key] = append(list, antigenID)
}

func (r *mansRuntime) popAntigens(ws, cardID string) []string {
	key := ws + ":" + cardID
	r.mu.Lock()
	defer r.mu.Unlock()
	list := r.antigens[key]
	delete(r.antigens, key)
	return list
}

func (r *mansRuntime) warn(op, ws string, err error) {
	if r.logger != nil {
		r.logger.Warn("mans episodic memory call failed (fail-open)", "op", op, "workspace", ws, "err", err)
	}
}

func mansSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-_")
	if len(out) > 63 {
		out = strings.TrimRight(out[:63], "-_")
	}
	if out == "" {
		return ""
	}
	first := out[0]
	if !((first >= 'a' && first <= 'z') || (first >= '0' && first <= '9')) {
		return ""
	}
	return out
}

func mansID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '.' || r == '_' || r == ':' || r == '/' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := b.String()
	if len(out) > 63 {
		out = out[:63]
	}
	return out
}

func mansShortHash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:8])
}

func mansEvidenceHash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(sum[:])
}

func mansTrunc(raw string, maxBytes int) string {
	s := strings.TrimSpace(raw)
	if len(s) <= maxBytes {
		return s
	}
	n := maxBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return strings.TrimSpace(s[:n])
}

func mansFirstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}
