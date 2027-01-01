package formalspec

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ConformanceLanguage identifies the property-test runner language in a workspace repo.
type ConformanceLanguage string

const (
	LangGo   ConformanceLanguage = "go"
	LangTS   ConformanceLanguage = "ts"
	LangRust ConformanceLanguage = "rust"
)

// IllegalMutationAction marks a deterministic 1-step negative trace mutation.
const IllegalMutationAction = "__UKAR_MUTATION_ILLEGAL_STEP__"

// TraceStep represents one observed execution step exported by a property test.
type TraceStep struct {
	Step   int            `json:"step"`
	Action string         `json:"action"`
	State  map[string]any `json:"state"`
}

// ParseTraceJSONL parses and validates a JSONL execution trace.
func ParseTraceJSONL(raw []byte) ([]TraceStep, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, fmt.Errorf("formalspec: trace.jsonl is empty")
	}
	var steps []TraceStep
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	lineNo := 0
	prevStep := -1
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var st TraceStep
		if err := json.Unmarshal([]byte(line), &st); err != nil {
			return nil, fmt.Errorf("formalspec: trace line %d: invalid JSON: %w", lineNo, err)
		}
		if strings.TrimSpace(st.Action) == "" {
			return nil, fmt.Errorf("formalspec: trace line %d: action is required", lineNo)
		}
		if st.State == nil {
			return nil, fmt.Errorf("formalspec: trace line %d: state object is required", lineNo)
		}
		if st.Step <= prevStep {
			return nil, fmt.Errorf("formalspec: trace line %d: step %d must increase past %d", lineNo, st.Step, prevStep)
		}
		prevStep = st.Step
		steps = append(steps, st)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("formalspec: scan trace: %w", err)
	}
	if len(steps) == 0 {
		return nil, fmt.Errorf("formalspec: trace.jsonl contains no steps")
	}
	return steps, nil
}

// EncodeTraceJSONL serializes trace steps back to newline-delimited JSON.
func EncodeTraceJSONL(steps []TraceStep) ([]byte, error) {
	var buf bytes.Buffer
	for _, st := range steps {
		b, err := json.Marshal(st)
		if err != nil {
			return nil, err
		}
		buf.Write(b)
		buf.WriteByte('\n')
	}
	return buf.Bytes(), nil
}

// BuildNegativeMutationTrace appends one deterministic illegal step so a
// non-tautological SpecTrace.tla validator must reject the mutated trace.
func BuildNegativeMutationTrace(steps []TraceStep) ([]TraceStep, string) {
	out := make([]TraceStep, len(steps), len(steps)+1)
	copy(out, steps)
	nextStep := 1
	if len(out) > 0 {
		nextStep = out[len(out)-1].Step + 1
	}
	out = append(out, TraceStep{
		Step:   nextStep,
		Action: IllegalMutationAction,
		State:  map[string]any{"__ukar_mutated": true},
	})
	return out, fmt.Sprintf("append illegal step %d (%s)", nextStep, IllegalMutationAction)
}

// CheckSpecWeakening flags removed INVARIANT/PROPERTY names or trivial "== TRUE"
// invariants introduced compared to prevTLA.
func CheckSpecWeakening(prevTLA, curTLA string) []string {
	var issues []string
	prevInvs := extractDeclNames(prevTLA, "INVARIANT")
	curInvs := extractDeclNames(curTLA, "INVARIANT")
	for name := range prevInvs {
		if !curInvs[name] {
			issues = append(issues, fmt.Sprintf("removed INVARIANT %s", name))
		}
	}
	prevProps := extractDeclNames(prevTLA, "PROPERTY")
	curProps := extractDeclNames(curTLA, "PROPERTY")
	for name := range prevProps {
		if !curProps[name] {
			issues = append(issues, fmt.Sprintf("removed PROPERTY %s", name))
		}
	}
	prevTriv := extractTrivialTrueDefs(prevTLA)
	curTriv := extractTrivialTrueDefs(curTLA)
	for name := range curTriv {
		if !prevTriv[name] {
			issues = append(issues, fmt.Sprintf("trivial TRUE definition added for %s", name))
		}
	}
	sort.Strings(issues)
	return issues
}

func extractDeclNames(tla, kw string) map[string]bool {
	out := map[string]bool{}
	for _, raw := range strings.Split(tla, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, kw+" ") || strings.HasPrefix(line, kw+"\t") {
			rest := strings.TrimSpace(strings.TrimPrefix(line, kw))
			for _, tok := range strings.Fields(rest) {
				if tok != "" && !strings.HasPrefix(tok, "\\*") {
					out[tok] = true
				}
			}
		}
	}
	return out
}

func extractTrivialTrueDefs(tla string) map[string]bool {
	out := map[string]bool{}
	for _, raw := range strings.Split(tla, "\n") {
		line := strings.TrimSpace(raw)
		if lhs, rhs, ok := strings.Cut(line, "=="); ok {
			if strings.EqualFold(strings.TrimSpace(rhs), "TRUE") {
				name := strings.TrimSpace(lhs)
				if name != "" {
					out[name] = true
				}
			}
		}
	}
	return out
}

// ParseCoverageReport reads either a Go coverprofile or a JSON coverage map
// ({"files":{"rel/path":72.5}}) and verifies every covered file has > 0% coverage.
func ParseCoverageReport(raw []byte, coveredFiles []string) (map[string]float64, []string) {
	pcts := map[string]float64{}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 {
		if trimmed[0] == '{' {
			var doc struct {
				Files map[string]float64 `json:"files"`
			}
			if err := json.Unmarshal(trimmed, &doc); err == nil && doc.Files != nil {
				for k, v := range doc.Files {
					pcts[strings.TrimSpace(k)] = v
				}
			}
		} else {
			totals := map[string]int{}
			hit := map[string]int{}
			for _, rawLine := range strings.Split(string(trimmed), "\n") {
				line := strings.TrimSpace(rawLine)
				if line == "" || strings.HasPrefix(line, "mode:") {
					continue
				}
				fields := strings.Fields(line)
				if len(fields) != 3 {
					continue
				}
				filePart, _, ok := strings.Cut(fields[0], ":")
				if !ok {
					continue
				}
				stmts, err1 := strconv.Atoi(fields[1])
				cnt, err2 := strconv.Atoi(fields[2])
				if err1 != nil || err2 != nil || stmts <= 0 {
					continue
				}
				totals[filePart] += stmts
				if cnt > 0 {
					hit[filePart] += stmts
				}
			}
			for f, tot := range totals {
				if tot > 0 {
					pcts[f] = (float64(hit[f]) * 100.0) / float64(tot)
				}
			}
		}
	}

	var issues []string
	for _, want := range coveredFiles {
		w := strings.TrimSpace(want)
		if w == "" {
			continue
		}
		best, found := matchCoveragePath(pcts, w)
		if !found {
			issues = append(issues, fmt.Sprintf("missing coverage for %s", w))
		} else if best <= 0 {
			issues = append(issues, fmt.Sprintf("zero coverage (0%%) for %s", w))
		}
	}
	return pcts, issues
}

func matchCoveragePath(pcts map[string]float64, rel string) (float64, bool) {
	if v, ok := pcts[rel]; ok {
		return v, true
	}
	norm := strings.ReplaceAll(rel, "\\", "/")
	for k, v := range pcts {
		nk := strings.ReplaceAll(k, "\\", "/")
		if nk == norm || strings.HasSuffix(nk, "/"+norm) {
			return v, true
		}
	}
	return 0, false
}

// VerificationAttestation binds a conformance run to immutable SHA-256 digests.
type VerificationAttestation struct {
	SpecID                 string             `json:"spec_id"`
	CardID                 string             `json:"card_id,omitempty"`
	WorkspaceID            string             `json:"workspace_id,omitempty"`
	SyncCommit             string             `json:"sync_commit"`
	SpecSHA256             string             `json:"spec_sha256"`
	TraceSpecSHA256        string             `json:"trace_spec_sha256"`
	TraceSHA256            string             `json:"trace_sha256"`
	CoveredFileHashes      map[string]string  `json:"covered_file_hashes"`
	CoveragePctByFile      map[string]float64 `json:"coverage_pct_by_file"`
	TraceSteps             int                `json:"trace_steps"`
	Engine                 EngineInfo         `json:"engine"`
	PositiveTraceValid     bool               `json:"positive_trace_valid"`
	NegativeMutationCaught bool               `json:"negative_mutation_caught"`
	DeadActions            []string           `json:"dead_actions,omitempty"`
	SpecWeakeningIssues    []string           `json:"spec_weakening_issues,omitempty"`
	AttestationSHA256      string             `json:"attestation_sha256"`
	CreatedAt              time.Time          `json:"created_at"`
}

// ComputeAttestationHash computes the canonical SHA-256 digest over all attestation fields except AttestationSHA256.
func (a VerificationAttestation) ComputeAttestationHash() string {
	copyA := a
	copyA.AttestationSHA256 = ""
	raw, _ := json.Marshal(copyA)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// VerifyAttestationIntegrity returns true iff AttestationSHA256 matches the recomputed digest.
func (a VerificationAttestation) VerifyAttestationIntegrity() bool {
	return a.AttestationSHA256 != "" && a.AttestationSHA256 == a.ComputeAttestationHash()
}

// ProptestScaffoldInput describes inputs for generating a conformance scaffold.
type ProptestScaffoldInput struct {
	SpecID       string              `json:"spec_id"`
	CardID       string              `json:"card_id,omitempty"`
	SpecModule   string              `json:"spec_module"`
	Language     ConformanceLanguage `json:"language"`
	Actions      []string            `json:"actions"`
	Invariants   []string            `json:"invariants"`
	CoveredFiles []string            `json:"covered_files"`
}

// ProptestScaffoldResult holds generated trace validator, adapter contract, and native starter test.
type ProptestScaffoldResult struct {
	SpecTraceTLA    string `json:"spec_trace_tla"`
	SpecTraceCfg    string `json:"spec_trace_cfg"`
	AdapterContract string `json:"adapter_contract"`
	StarterTest     string `json:"starter_test"`
}

// RenderConformanceScaffold generates SpecTrace.tla, SpecTrace.cfg, adapter contract,
// and a native property-test starter (rapid, fast-check, or proptest).
func RenderConformanceScaffold(in ProptestScaffoldInput) (ProptestScaffoldResult, error) {
	mod := strings.TrimSpace(in.SpecModule)
	if mod == "" {
		return ProptestScaffoldResult{}, fmt.Errorf("formalspec: spec_module is required")
	}
	lang := ConformanceLanguage(strings.ToLower(strings.TrimSpace(string(in.Language))))
	if lang == "" {
		lang = LangGo
	}
	if lang != LangGo && lang != LangTS && lang != LangRust {
		return ProptestScaffoldResult{}, fmt.Errorf("formalspec: unsupported language %q (want go|ts|rust)", lang)
	}
	traceMod := mod + "Trace"
	tla := fmt.Sprintf(
		"---- MODULE %s ----\nEXTENDS Naturals, Sequences, TLC, %s\n\nVARIABLE step\n\n"+
			"InitTrace == step = 1\n\n"+
			"NextTrace == /\\ step' = step + 1\n             /\\ FALSE \\* Replace with refinement mapping alpha(trace[step])\n\n"+
			"SpecTrace == InitTrace /\\ [][NextTrace]_step\n====\n",
		traceMod, mod,
	)
	var cfgBuf strings.Builder
	cfgBuf.WriteString("SPECIFICATION SpecTrace\n")
	for _, inv := range in.Invariants {
		if t := strings.TrimSpace(inv); t != "" {
			fmt.Fprintf(&cfgBuf, "INVARIANT %s\n", t)
		}
	}
	contractObj := map[string]any{
		"spec_id":       in.SpecID,
		"spec_module":   mod,
		"language":      lang,
		"trace_format":  "jsonl",
		"step_schema":   map[string]string{"step": "int (strictly increasing)", "action": "string", "state": "object (alpha projection)"},
		"actions":       in.Actions,
		"invariants":    in.Invariants,
		"covered_files": in.CoveredFiles,
	}
	contractJSON, _ := json.MarshalIndent(contractObj, "", "  ")
	return ProptestScaffoldResult{
		SpecTraceTLA:    tla,
		SpecTraceCfg:    cfgBuf.String(),
		AdapterContract: string(contractJSON) + "\n",
		StarterTest:     renderStarterTest(lang, mod, in.Actions),
	}, nil
}

func renderStarterTest(lang ConformanceLanguage, mod string, actions []string) string {
	firstAct := "Step"
	if len(actions) > 0 && strings.TrimSpace(actions[0]) != "" {
		firstAct = strings.TrimSpace(actions[0])
	}
	switch lang {
	case LangTS:
		return fmt.Sprintf("import fc from 'fast-check';\n// Emit trace.jsonl steps for %s (%s) against real production code.\n", mod, firstAct)
	case LangRust:
		return fmt.Sprintf("use proptest::prelude::*;\n// Emit trace.jsonl steps for %s (%s) against real production code.\n", mod, firstAct)
	default:
		return fmt.Sprintf("package conformance_test\n\nimport (\n\t\"testing\"\n\t\"pgregory.net/rapid\"\n)\n\nfunc Test%sConformance(t *testing.T) {\n\trapid.Check(t, func(rt *rapid.T) {\n\t\t_ = %q // Execute real production code and emit trace.jsonl.\n\t})\n}\n", sanitizeIdent(mod), firstAct)
	}
}
