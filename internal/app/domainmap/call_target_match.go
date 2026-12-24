package dmapp

// call_target_match.go — joinability of call targets after an analysis
// (CD-DOMAINMAP-CROSS-FILE-CALL-CONFORMANCE; vault 12-Scope-Docs/CD-DOMAINMAP-CROSS-FILE-CALL-CONFORMANCE.md).

import (
	"log/slog"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

// CallTargetSummary counts the call relations of one extraction and how many of them end at an
// entity of the same extraction. It measures joinability of names, not correctness of the callee.
type CallTargetSummary struct {
	Calls   int
	Matched int
}

// SummarizeCallTargets counts the calls relations whose target is the name of one of the entities.
func SummarizeCallTargets(entities []domainmap.CodeEntity, relations []domainmap.Relation) CallTargetSummary {
	known := make(map[string]struct{}, len(entities))
	for _, e := range entities {
		known[e.FQN] = struct{}{}
	}
	var s CallTargetSummary
	for _, r := range relations {
		if r.Kind != domainmap.RelationKindCalls {
			continue
		}
		s.Calls++
		if _, ok := known[r.To]; ok {
			s.Matched++
		}
	}
	return s
}

// Rate is matched over calls; ok is false when the extraction has no call relations.
func (s CallTargetSummary) Rate() (rate float64, ok bool) {
	if s.Calls == 0 {
		return 0, false
	}
	return float64(s.Matched) / float64(s.Calls), true
}

// LogCallTargets writes one line per analysis. With no call relations it logs the zero count and no rate.
func LogCallTargets(l *slog.Logger, opts domainmap.ExtractOptions, s CallTargetSummary) {
	attrs := []any{"workspace", opts.WorkspaceID, "root", opts.Root, "language", opts.Language,
		"mode", string(opts.Mode), "calls", s.Calls, "matched", s.Matched}
	if rate, ok := s.Rate(); ok {
		attrs = append(attrs, "rate", rate)
	}
	l.Info("domainmap call-target match", attrs...)
}
