// Package mcppolicy executes the MCP output policy around in-process tool calls.
package mcppolicy

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	domain "github.com/samuraisatoshi/ukar/internal/domain/mcppolicy"
)

var (
	leanFormat = map[domain.ToolClass]string{
		domain.ClassMutation: "receipt",
		domain.ClassGet:      "brief",
		domain.ClassList:     "brief",
		domain.ClassSearch:   "brief",
		domain.ClassRead:     "brief",
	}

	proxyOnlyKeys = []string{"fresh"}

	formatCompatible = map[string]bool{
		"kanban_card-get": true,
	}
)

// Options configures a Service instance.
type Options struct {
	Setting   domain.ProfileSetting
	Store     *domain.DedupeStore
	Epochs    domain.EpochReader
	Refs      domain.RefPutter
	Telemetry domain.TelemetrySink
	Clock     func() time.Time
	Warn      func(string)
}

// Request describes one policy-mediated MCP tool call.
type Request struct {
	Tool        string
	WorkspaceID string
	SessionID   string
	Body        map[string]any
	OwnKeys     map[string]bool
	Params      map[string]any
}

// ExecResult is the raw outcome returned by the underlying tool handler.
type ExecResult struct {
	Value     any
	IsError   bool
	ErrorText string
}

// Result is the policy-shaped outcome returned to the MCP transport layer.
type Result struct {
	Value     any
	IsError   bool
	ErrorText string
	Deduped   bool
	Truncated bool
	RefFailed bool
}

// Executor runs the underlying tool call with the policy-adjusted request body.
type Executor func(ctx context.Context, body map[string]any) ExecResult

// Service enforces format injection, if_hash deduplication, and ref-backed capping.
type Service struct {
	setting   domain.ProfileSetting
	store     *domain.DedupeStore
	epochs    domain.EpochReader
	refs      domain.RefPutter
	telemetry domain.TelemetrySink
	clock     func() time.Time
	warn      func(string)

	mu       sync.Mutex
	counters map[string]int
}

// NewService constructs a Service with safe defaults for optional collaborators.
func NewService(opts Options) *Service {
	setting := opts.Setting
	if setting == "" {
		setting = domain.SettingAuto
	}
	store := opts.Store
	if store == nil {
		store = domain.NewDedupeStore()
	}
	clock := opts.Clock
	if clock == nil {
		clock = time.Now
	}
	warn := opts.Warn
	if warn == nil {
		warn = func(string) {}
	}
	return &Service{
		setting:   setting,
		store:     store,
		epochs:    opts.Epochs,
		refs:      opts.Refs,
		telemetry: opts.Telemetry,
		clock:     clock,
		warn:      warn,
		counters:  make(map[string]int),
	}
}

// Setting returns the configured ProfileSetting.
func (s *Service) Setting() domain.ProfileSetting {
	return s.setting
}

// EffectiveProfile resolves auto to lean because ukar-core serves X-Ukar-Wire: v1.
func (s *Service) EffectiveProfile() domain.ToolProfile {
	switch s.setting {
	case domain.SettingOff:
		return domain.ProfileOff
	case domain.SettingLegacy:
		return domain.ProfileLegacy
	case domain.SettingLean, domain.SettingAuto:
		return domain.ProfileLean
	default:
		return domain.ProfileLean
	}
}

type callPlan struct {
	tool       string
	class      domain.ToolClass
	workspace  string
	sessionID  string
	callNo     int
	hasCallNo  bool
	profile    domain.ToolProfile
	body       map[string]any
	full       bool
	maxChars   int
	limitLines int
	dedupeKey  string
	epoch      int
	verify     *domain.DedupeEntry
}

// Run executes exec under the active policy, failing open on policy or ref errors.
func (s *Service) Run(ctx context.Context, req Request, exec Executor) Result {
	if s.setting == domain.SettingOff {
		raw := exec(ctx, req.Body)
		return Result{Value: raw.Value, IsError: raw.IsError, ErrorText: raw.ErrorText}
	}
	start := s.clock()
	plan := s.prepare(req)
	raw := exec(ctx, plan.body)
	res := s.finish(ctx, plan, raw)
	s.record(plan, res, s.clock().Sub(start))
	return res
}

func (s *Service) nextCallNo(sessionID string) (int, bool) {
	if sessionID == "" {
		return 0, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.counters[sessionID]++
	return s.counters[sessionID], true
}

func (s *Service) readEpoch(sessionID string) int {
	if s.epochs == nil || sessionID == "" {
		return 0
	}
	return s.epochs.Read(sessionID)
}

func (s *Service) prepare(req Request) callPlan {
	tool := domain.NormalizeToolName(req.Tool)
	callNo, hasCallNo := s.nextCallNo(req.SessionID)
	profile := s.EffectiveProfile()
	body := cloneMap(req.Body)
	plan := callPlan{
		tool:      tool,
		class:     domain.Classify(tool),
		workspace: req.WorkspaceID,
		sessionID: req.SessionID,
		callNo:    callNo,
		hasCallNo: hasCallNo,
		profile:   profile,
		body:      body,
	}
	if profile != domain.ProfileLean {
		return plan
	}
	for k, v := range req.Params {
		if _, exists := body[k]; !exists {
			body[k] = v
		}
	}
	fresh, _ := body["fresh"].(bool)
	for _, k := range proxyOnlyKeys {
		delete(body, k)
	}
	if fullBool, ok := body["full"].(bool); ok && fullBool {
		plan.full = true
	}
	if fmtStr, ok := body["format"].(string); ok && fmtStr == "full" {
		plan.full = true
	}
	if mc, ok := toPositiveInt(body["max_chars"]); ok {
		plan.maxChars = mc
	}
	if ll, ok := toPositiveInt(body["limit"]); ok {
		plan.limitLines = ll
	}
	if fmtVal, hasFmt := leanFormat[plan.class]; hasFmt {
		ownsFormat := req.OwnKeys["format"] && !formatCompatible[tool]
		_, alreadySet := body["format"]
		if !alreadySet && !plan.full && !ownsFormat {
			body["format"] = fmtVal
		}
	}
	if !domain.SupportsIfHash(tool) || plan.class == domain.ClassRaw || req.SessionID == "" || !hasCallNo {
		return plan
	}
	plan.dedupeKey = domain.DedupeKey(tool, body)
	plan.epoch = s.readEpoch(req.SessionID)
	if fresh {
		return plan
	}
	prev, ok := s.store.Get(req.SessionID, plan.dedupeKey)
	if !ok || prev.Epoch != plan.epoch || prev.Hash == "" {
		return plan
	}
	gap := callNo - prev.Call
	if gap > 0 && gap < domain.VerifiedWindow {
		body["if_hash"] = prev.Hash
		cp := prev
		plan.verify = &cp
	}
	return plan
}

func (s *Service) finish(ctx context.Context, plan callPlan, raw ExecResult) Result {
	plain := Result{Value: raw.Value, IsError: raw.IsError, ErrorText: raw.ErrorText}
	if plan.profile != domain.ProfileLean || plan.class == domain.ClassRaw {
		return plain
	}
	if raw.IsError {
		return s.capError(ctx, plan, raw)
	}
	if plan.verify != nil && domain.IsUnchanged(raw.Value) {
		hash := plan.verify.Hash
		if hash == "" {
			hash = domain.ExtractHash(raw.Value)
		}
		return Result{
			Value:   domain.VerifiedStub(plan.verify.Call, hash),
			Deduped: true,
		}
	}
	errorLike := domain.IsErrorLike(raw.Value)
	if plan.dedupeKey != "" && plan.hasCallNo && !errorLike {
		hash := domain.ExtractHash(raw.Value)
		s.store.Set(plan.sessionID, plan.dedupeKey, domain.DedupeEntry{
			Call:  plan.callNo,
			Hash:  hash,
			Epoch: plan.epoch,
		})
	}
	opts := domain.CapOptions{
		Class:      plan.class,
		Hot:        domain.HotParamTools[plan.tool],
		Full:       plan.full,
		MaxChars:   plan.maxChars,
		LimitLines: plan.limitLines,
	}
	if !domain.WouldCut(raw.Value, opts) {
		return plain
	}
	text := stringifyFull(raw.Value)
	refID, ok := s.putRef(ctx, plan, text)
	if !ok {
		plain.RefFailed = true
		return plain
	}
	if errorLike && s.telemetry != nil {
		s.telemetry.LogError(plan.tool, plan.sessionID, text)
	}
	opts.Ref = refID
	capped := domain.CapResult(raw.Value, opts)
	return Result{Value: capped.Value, Truncated: capped.Truncated}
}

func (s *Service) capError(ctx context.Context, plan callPlan, raw ExecResult) Result {
	if !domain.ErrorTooLong(raw.ErrorText) {
		return Result{Value: raw.Value, IsError: true, ErrorText: raw.ErrorText}
	}
	refID, ok := s.putRef(ctx, plan, raw.ErrorText)
	if !ok {
		return Result{Value: raw.Value, IsError: true, ErrorText: raw.ErrorText, RefFailed: true}
	}
	if s.telemetry != nil {
		s.telemetry.LogError(plan.tool, plan.sessionID, raw.ErrorText)
	}
	capped, cut := domain.CapErrorText(raw.ErrorText, refID, domain.ErrorTokens)
	return Result{Value: raw.Value, IsError: true, ErrorText: capped, Truncated: cut}
}

func (s *Service) putRef(ctx context.Context, plan callPlan, text string) (string, bool) {
	if s.refs == nil {
		return "", false
	}
	refID, err := s.refs.Put(ctx, plan.workspace, plan.tool, text)
	if err != nil || refID == "" {
		msg := "empty ref"
		if err != nil {
			msg = err.Error()
		}
		if len(msg) > 200 {
			msg = msg[:200]
		}
		s.warn(fmt.Sprintf("[ukar-mcp policy] ref.put failed for %s: %s; core result returned unchanged", plan.tool, msg))
		return "", false
	}
	return refID, true
}

func (s *Service) record(plan callPlan, res Result, elapsed time.Duration) {
	if s.telemetry == nil {
		return
	}
	var payload any = res.Value
	if res.IsError {
		payload = res.ErrorText
	}
	text := domain.Serialize(payload)
	s.telemetry.Write(domain.TelemetryEvent{
		Timestamp: s.clock().UTC(),
		Tool:      plan.tool,
		Class:     plan.class,
		Profile:   plan.profile,
		Bytes:     len(text),
		Tokens:    (len(text) + 3) / 4,
		Deduped:   res.Deduped,
		Truncated: res.Truncated,
		RefFailed: res.RefFailed,
		IsError:   res.IsError,
		SessionID: plan.sessionID,
		Duration:  elapsed,
	})
}

func cloneMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func toPositiveInt(v any) (int, bool) {
	switch t := v.(type) {
	case int:
		if t > 0 {
			return t, true
		}
	case int64:
		if t > 0 {
			return int(t), true
		}
	case float64:
		if t > 0 {
			return int(t), true
		}
	}
	return 0, false
}

func stringifyFull(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return domain.Serialize(v)
	}
	return string(b)
}
