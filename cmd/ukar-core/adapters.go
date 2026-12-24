package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	apprd "github.com/samuraisatoshi/ukar/internal/app/roadmap"
	swarmapp "github.com/samuraisatoshi/ukar/internal/app/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/domain/iac"
	"github.com/samuraisatoshi/ukar/internal/domain/kanban"
	domrag "github.com/samuraisatoshi/ukar/internal/domain/rag"
	"github.com/samuraisatoshi/ukar/internal/domain/swarm"
	"github.com/samuraisatoshi/ukar/internal/domain/tokenmetrics"
	kbhttp "github.com/samuraisatoshi/ukar/internal/infra/httpapi/kanban"
)

// systemClock is the production Clock shared by every bounded context.
type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

var (
	_ kanban.Clock    = systemClock{}
	_ iac.Clock       = systemClock{}
	_ deploy.Clock    = systemClock{}
	_ domainmap.Clock = systemClock{}
)

// epicCardResolver adapts kanban.CardQuerier to the EpicCardResolver interface (CD-735).
type epicCardResolver struct{ q kanban.CardQuerier }

func (e epicCardResolver) CardIDsByEpic(ctx context.Context, epicID string) ([]string, error) {
	cards, err := e.q.ByEpic(ctx, epicID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(cards))
	for _, c := range cards {
		ids = append(ids, c.ID)
	}
	return ids, nil
}

// epicCostAdapter implements apprd.EpicCostSource (CD-735: roadmap cost rollup).
type epicCostAdapter struct {
	cards kanban.CardQuerier
	tm    *tokenmetrics.UseCases
}

func (a epicCostAdapter) EpicCost(ctx context.Context, epicID string) (apprd.EpicCost, error) {
	cards, err := a.cards.ByEpic(ctx, epicID)
	if err != nil {
		return apprd.EpicCost{}, err
	}
	ids := make([]string, 0, len(cards))
	for _, c := range cards {
		ids = append(ids, c.ID)
	}
	rep, err := a.tm.EpicReport(ctx, tokenmetrics.EpicReportCmd{EpicID: epicID, CardIDs: ids})
	if err != nil {
		return apprd.EpicCost{}, err
	}
	return apprd.EpicCost{
		EpicID:      rep.EpicID,
		TotalInput:  rep.TotalInput,
		TotalOutput: rep.TotalOutput,
		RecordCount: rep.RecordCount,
		CostUSD:     rep.CostUSD,
		CardCount:   rep.CardCount,
	}, nil
}

// cardCostAdapter implements kbhttp.CardCostSource (CD-736: card-move cost surfacing).
type cardCostAdapter struct{ tm *tokenmetrics.UseCases }

func (a cardCostAdapter) CardCost(ctx context.Context, cardID string) (kbhttp.CardCostInfo, bool) {
	rows, err := a.tm.CardReport(ctx, tokenmetrics.CardReportCmd{CardID: cardID})
	if err != nil || len(rows) == 0 {
		return kbhttp.CardCostInfo{}, false
	}
	r := rows[0]
	cost := r.CostUSD
	if cost == 0 && r.TotalTokens() > 0 {
		cost = tokenmetrics.ComputeCostUSD("", r.TotalInput, r.TotalOutput)
	}
	return kbhttp.CardCostInfo{CostUSD: cost, TotalTokens: r.TotalTokens(), RecordCount: r.RecordCount}, true
}

// sprintCostAdapter implements kbhttp.SprintCostSource (CD-736: sprint-close cost).
type sprintCostAdapter struct{ tm *tokenmetrics.UseCases }

func (a sprintCostAdapter) SprintCost(ctx context.Context, sprintID string) (kbhttp.SprintCostInfo, bool) {
	rows, err := a.tm.SprintReport(ctx, tokenmetrics.SprintReportCmd{SprintID: sprintID})
	if err != nil || len(rows) == 0 {
		return kbhttp.SprintCostInfo{}, false
	}
	r := rows[0]
	cost := r.CostUSD
	if cost == 0 && r.TotalTokens() > 0 {
		cost = tokenmetrics.ComputeCostUSD("", r.TotalInput, r.TotalOutput)
	}
	return kbhttp.SprintCostInfo{CostUSD: cost, TotalTokens: r.TotalTokens(), RecordCount: r.RecordCount}, true
}

// swarmTapEmitter wraps SwarmEmitter and feeds each successfully emitted event
// into the projection, keeping snapshot state consistent (EP-019). It also
// detects swarm-run completion (CD-SWARM-RUN-AGGREGATE): after each event the
// finisher notifies exactly once when the run is sealed and every worker is
// terminal. The seal call runs the same finisher, so either order works.
type swarmTapEmitter struct {
	inner    swarm.SwarmEmitter
	proj     *swarmapp.SwarmProjection
	finisher *swarmapp.RunFinisher
}

func (t *swarmTapEmitter) Emit(ctx context.Context, event swarm.SwarmEvent) error {
	err := t.inner.Emit(ctx, event)
	if err != nil {
		return err
	}
	if applyErr := t.proj.Apply(event); applyErr != nil {
		return nil
	}
	if _, finishErr := t.finisher.Check(ctx, event.RunID); finishErr != nil {
		slog.Error("swarm: run completion notify failed", "runID", event.RunID, "err", finishErr)
	}
	return nil
}

func (t *swarmTapEmitter) Subscribe(workerID swarm.WorkerID) (<-chan swarm.SwarmEvent, func()) {
	return t.inner.Subscribe(workerID)
}

func (t *swarmTapEmitter) Close() { t.inner.Close() }

var _ swarm.SwarmEmitter = (*swarmTapEmitter)(nil)

// maskDSN returns a safe DSN representation for log messages.
func maskDSN(dsn string) string {
	if dsn == "" {
		return "(empty)"
	}
	atIdx := strings.LastIndex(dsn, "@")
	if atIdx < 0 {
		return "postgres://(masked)"
	}
	schemeEnd := strings.Index(dsn, "://")
	if schemeEnd < 0 {
		return "postgres://(masked)"
	}
	return dsn[:schemeEnd+3] + "***:***@" + dsn[atIdx+1:]
}

// oracleIndexer is the minimal interface for oracle guide auto-reindex.
type oracleIndexer interface {
	IndexOracle(ctx context.Context, docs ...domrag.Document) error
	SearchOracle(ctx context.Context, query string, k int) ([]domrag.Result, error)
}

// indexOracleGuides scans docs/oracle-guides/*.md and upserts them into the oracle
// RAG namespace. Idempotent — skips if namespace already has content (CD-650).
func indexOracleGuides(ctx context.Context, svc oracleIndexer, logger *slog.Logger) error {
	existing, _ := svc.SearchOracle(ctx, "workspace sprint card grooming", 1)
	if len(existing) > 0 {
		logger.Info("oracle auto-reindex: namespace populated, skipping", "docs", len(existing))
		return nil
	}

	base := os.Getenv("UKAR_ORACLE_GUIDES_PATH")
	if base == "" {
		wd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("oracle-reindex: getwd: %w", err)
		}
		base = filepath.Join(wd, "docs", "oracle-guides")
	}

	entries, err := os.ReadDir(base)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("oracle-reindex: readdir %s: %w", base, err)
	}

	var docs []domrag.Document
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		fpath := filepath.Join(base, e.Name())
		data, readErr := os.ReadFile(fpath)
		if readErr != nil {
			logger.Warn("oracle-reindex: skip file", "file", e.Name(), "err", readErr)
			continue
		}
		id := "oracle-guide-startup-" + strings.TrimSuffix(e.Name(), ".md")
		docs = append(docs, domrag.Document{
			ID:     id,
			Source: filepath.Join("docs", "oracle-guides", e.Name()),
			Text:   string(data),
			Metadata: map[string]string{
				"namespace": "oracle",
				"source":    "auto-reindex",
			},
		})
	}
	if len(docs) == 0 {
		return nil
	}
	if err := svc.IndexOracle(ctx, docs...); err != nil {
		return fmt.Errorf("oracle-reindex: index: %w", err)
	}
	logger.Info("oracle auto-reindex: indexed guides", "count", len(docs))
	return nil
}
