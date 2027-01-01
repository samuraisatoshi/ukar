package extplugin

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

const (
	// PrecheckVerdictAllow marks low-risk actions with no matching unresolved antigens.
	PrecheckVerdictAllow = "ALLOW"
	// PrecheckVerdictCaution marks actions with elevated historical risk or matching antigens.
	PrecheckVerdictCaution = "CAUTION"
	// PrecheckVerdictBlock marks actions blocked by high historical risk or causal priors.
	PrecheckVerdictBlock = "BLOCK"
)

var (
	ephemeralIDRE = regexp.MustCompile(`(?i)^(?:cd|ct|kb|ep|sp|fa|sess|run|w|bot|ag|pp|lm|ritem|release)-[a-z0-9][a-z0-9._-]*$`)
	uuidRE        = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	timestampRE   = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)
	digitsOnlyRE  = regexp.MustCompile(`^\d+$`)
	topicStop     = map[string]bool{
		"the": true, "and": true, "for": true, "with": true, "from": true, "into": true,
		"that": true, "this": true, "when": true, "then": true, "use": true, "add": true,
		"fix": true, "run": true, "all": true, "new": true, "not": true, "are": true,
		"was": true, "has": true, "have": true, "via": true, "per": true, "onto": true,
	}
)

// CanonicalTopic derives a low-entropy, reusable MANS topic slug (<= 63 bytes).
// Ephemeral IDs (cards, tasks, KB entries, UUIDs, dates, pure numbers) are discarded.
func CanonicalTopic(parts ...string) string {
	for _, raw := range parts {
		s := strings.TrimSpace(raw)
		if s == "" || isEphemeralToken(s) {
			continue
		}
		if slug := slugifyTopic(s); slug != "" && slug != "general" {
			return slug
		}
	}
	return "general"
}

func isEphemeralToken(s string) bool {
	return ephemeralIDRE.MatchString(s) || uuidRE.MatchString(s) || timestampRE.MatchString(s) || digitsOnlyRE.MatchString(s)
}

func slugifyTopic(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" {
		return ""
	}
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() == 0 {
			return
		}
		tok := cur.String()
		cur.Reset()
		if len(tok) < 2 || digitsOnlyRE.MatchString(tok) || topicStop[tok] {
			return
		}
		tokens = append(tokens, tok)
	}
	// Strip known ephemeral prefix groups inside multi-word strings.
	for _, word := range strings.Fields(lower) {
		if isEphemeralToken(strings.Trim(word, "[]():,;\"'")) {
			continue
		}
		for _, r := range word {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				cur.WriteRune(r)
			} else {
				flush()
			}
		}
		flush()
		if len(tokens) >= 4 {
			break
		}
	}
	if len(tokens) == 0 {
		return ""
	}
	var out strings.Builder
	for _, tok := range tokens {
		if out.Len() == 0 {
			if len(tok) > 63 {
				return tok[:63]
			}
			out.WriteString(tok)
			continue
		}
		if out.Len()+1+len(tok) > 63 {
			break
		}
		out.WriteByte('-')
		out.WriteString(tok)
	}
	return strings.Trim(out.String(), "-")
}

// PrecheckRequest mirrors MANS v0.15 mans_precheck inputs.
type PrecheckRequest struct {
	Workspace string `json:"workspace,omitempty"`
	Topic     string `json:"topic,omitempty"`
	Action    string `json:"action,omitempty"`
}

// PrecheckAntigen captures one unresolved immune antigen returned by mans_precheck.
type PrecheckAntigen struct {
	ID      string `json:"id"`
	Summary string `json:"summary"`
}

// PrecheckResponse mirrors MANS v0.15 mans_precheck output.
type PrecheckResponse struct {
	OK           bool              `json:"ok"`
	Verdict      string            `json:"verdict"`
	RiskBP       int               `json:"risk_bp"`
	UncertaintyQ int               `json:"uncertainty_q,omitempty"`
	PriorHits    int               `json:"prior_hits,omitempty"`
	PriorsLoaded int               `json:"priors_loaded,omitempty"`
	JEPALoaded   int               `json:"jepa_loaded,omitempty"`
	Antigens     []PrecheckAntigen `json:"antigens,omitempty"`
	Source       string            `json:"source,omitempty"`
	Error        string            `json:"error,omitempty"`
}

// QuarantineReviewRequest mirrors MANS v0.15 mans_quarantine_review inputs.
type QuarantineReviewRequest struct {
	Workspace string `json:"workspace,omitempty"`
	Op        string `json:"op"`
	ClaimID   uint64 `json:"claim_id,omitempty"`
}

// QuarantineClaim captures one staged claim pending human or gate triage.
type QuarantineClaim struct {
	ClaimID  uint64 `json:"claim_id"`
	Subject  string `json:"subject,omitempty"`
	Payload  string `json:"payload,omitempty"`
	TTLSec   int    `json:"ttl_sec,omitempty"`
	TenantID uint64 `json:"tenant_id,omitempty"`
}

// QuarantineReviewResponse mirrors MANS v0.15 mans_quarantine_review output.
type QuarantineReviewResponse struct {
	OK             bool              `json:"ok"`
	Op             string            `json:"op"`
	Claims         []QuarantineClaim `json:"claims,omitempty"`
	ClaimID        uint64            `json:"claim_id,omitempty"`
	Promoted       bool              `json:"promoted,omitempty"`
	Rejected       bool              `json:"rejected,omitempty"`
	EpistemicGrade string            `json:"epistemic_grade,omitempty"`
	Error          string            `json:"error,omitempty"`
}

// EpisodicMemoryV15Port exposes MANS v0.15 Agent VM tools alongside EpisodicMemoryPort.
type EpisodicMemoryV15Port interface {
	Precheck(ctx context.Context, req PrecheckRequest) (PrecheckResponse, error)
	QuarantineReview(ctx context.Context, req QuarantineReviewRequest) (QuarantineReviewResponse, error)
}

// ValidatePrecheckRequest checks field bounds before sending mans_precheck.
func ValidatePrecheckRequest(req PrecheckRequest) error {
	if err := validateSlug("workspace", req.Workspace); err != nil {
		return err
	}
	if len(req.Topic) > 63 || len(req.Action) > 255 {
		return fmt.Errorf("%w: precheck topic or action exceeds max length", ErrInvalidContractRequest)
	}
	return nil
}

// ValidateQuarantineReviewRequest checks op and claim_id rules for mans_quarantine_review.
func ValidateQuarantineReviewRequest(req QuarantineReviewRequest) error {
	if err := validateSlug("workspace", req.Workspace); err != nil {
		return err
	}
	switch req.Op {
	case "list":
		return nil
	case "promote", "reject":
		if req.ClaimID < 1 {
			return fmt.Errorf("%w: claim_id is required for quarantine %s", ErrInvalidContractRequest, req.Op)
		}
		return nil
	default:
		return fmt.Errorf("%w: invalid quarantine op %q", ErrInvalidContractRequest, req.Op)
	}
}
