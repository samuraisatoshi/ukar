package deployhttp

// reverse_engineer_brief.go — format=brief projections of deploy.reverse-engineer and
// deploy.reconcile-graph (CD-DEPLOY-AUDIT-BRIEF-SHAPE). Full stays the default.

import (
	"net/http"

	"github.com/samuraisatoshi/ukar/internal/domain/deploy"
	"github.com/samuraisatoshi/ukar/internal/infra/httpapi/shape"
	"github.com/samuraisatoshi/ukar/internal/infra/httputil"
)

// auditBriefNext tells an agent how to get the detail that the brief leaves out.
const auditBriefNext = "Call deploy.reverse-engineer with service=<name> for the gaps, notes and env keys of one service, or with format full for every field."

// auditBriefLine is one service of the brief: state, runtime name, number of gaps and notes and,
// when the service is not read, the reason.
type auditBriefLine struct {
	Service     string `json:"service"`
	State       string `json:"state"`
	RuntimeName string `json:"runtime_name,omitempty"`
	Gaps        int    `json:"gaps"`
	Notes       int    `json:"notes,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

// auditBrief is the brief projection of deploy.reverse-engineer: the count per live
// state, the number of drift items (every item of the gap report) and one line per service.
type auditBrief struct {
	Env        string           `json:"env"`
	Provider   string           `json:"provider"`
	Project    string           `json:"project"`
	Region     string           `json:"region"`
	Ok         bool             `json:"ok"`
	States     map[string]int   `json:"states"`
	DriftItems int              `json:"drift_items"`
	Services   []auditBriefLine `json:"services"`
	Next       string           `json:"next"`
}

func toAuditBrief(r deploy.ReverseEngineerReport) auditBrief {
	b := auditBrief{
		Env: r.Env, Provider: r.Provider, Project: r.Project, Region: r.Region, Ok: r.Ok,
		States: map[string]int{}, Services: make([]auditBriefLine, 0, len(r.Services)), Next: auditBriefNext,
	}
	for _, s := range r.Services {
		state := s.Live.EffectiveState()
		line := auditBriefLine{Service: s.Service, State: string(state), RuntimeName: s.Live.RuntimeName, Gaps: len(s.Gaps), Notes: len(s.Notes)}
		if state != deploy.LiveStateRead {
			line.Reason = deploy.SkipReason(state, s.Live.RuntimeName)
		}
		b.States[line.State]++
		b.DriftItems += len(s.Gaps)
		b.Services = append(b.Services, line)
	}
	return b
}

// reconcileSkip is one skipped service with its reason.
type reconcileSkip struct {
	Service string `json:"service"`
	Reason  string `json:"reason"`
}

// reconcileBrief is the brief projection of deploy.reconcile-graph: the lists updated
// and skipped, with the reason of each skip beside its service.
type reconcileBrief struct {
	Env     string          `json:"env"`
	Updated []string        `json:"updated"`
	Skipped []reconcileSkip `json:"skipped"`
}

func toReconcileBrief(r deploy.ReconcileGraphResult) reconcileBrief {
	b := reconcileBrief{Env: r.Env, Updated: append([]string{}, r.Updated...), Skipped: make([]reconcileSkip, 0, len(r.Skipped))}
	for _, name := range r.Skipped {
		b.Skipped = append(b.Skipped, reconcileSkip{Service: name, Reason: r.Reasons[name]})
	}
	return b
}

// reverseBrief resolves the format of the two reverse-engineer reads: full (default) or
// brief. receipt means brief on a read. An unknown value is a 400 (ok=false).
func reverseBrief(w http.ResponseWriter, r *http.Request, bodyValue string) (brief, ok bool) {
	f, err := shape.Resolve(r, bodyValue)
	if err != nil {
		httputil.WriteError(w, http.StatusBadRequest, err.Error())
		return false, false
	}
	return f == shape.FormatBrief || f == shape.FormatReceipt, true
}
