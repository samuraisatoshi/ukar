package icgcompat

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/icg"
)

// Format names the layout of the captured document.
const Format = "icg-compat/v1"

// SessionID is the fixed session that Capture gives to the gate and plan calls.
const SessionID = "icg-compat-probe"

// PlanScope is the scope of the probe plan that Capture moves to approved.
const PlanScope = "icg-compat-probe"

const masked = "<masked>"

// ICGService is the ICG surface that Capture reads. *icgapp.Service satisfies it.
type ICGService interface {
	GateCheck(ctx context.Context, workspaceID, sessionID, env string) (icg.GateCheckResult, error)
	GraphView(ctx context.Context, workspaceID, sessionID, env string) (icg.Graph, error)
	ComplianceEval(ctx context.Context, workspaceID, sessionID, env, entityID string) (icgapp.EvalReport, error)
	PreviewCodegen(ctx context.Context, workspaceID, env string, types []string) (map[string]string, error)
	DeployScriptGen(ctx context.Context, workspaceID, env string, format icgapp.DeployFormat) (icgapp.DeployScriptResult, error)
}

// PlanService is the execution plan surface that Capture reads. *icgapp.ICGExecutionPlanService satisfies it.
type PlanService interface {
	Create(ctx context.Context, workspaceID, scope, env string, entityRefs, relationRefs, policyRefs []string) (icg.ExecutionPlan, error)
	Move(ctx context.Context, workspaceID, sessionID, id string, to icg.PlanStatus) (icg.ExecutionPlan, error)
}

// Target is one workspace and env pair to capture.
type Target struct {
	WorkspaceID string `json:"workspace"`
	Env         string `json:"env"`
}

// outcome keeps a value or the error text: an error is part of the behavior.
type outcome struct {
	Value any    `json:"value,omitempty"`
	Error string `json:"error,omitempty"`
}

func result(v any, err error) outcome {
	if err != nil {
		return outcome{Error: err.Error()}
	}
	return outcome{Value: v}
}

// Capture runs a fixed call order for each target on a throwaway copy and returns canonical JSON.
// The calls write state, so each revision needs its own fresh copy of the data.
// DeployScriptGen writes files under the working directory, so the caller runs Capture in a scratch directory.
func Capture(ctx context.Context, svc ICGService, plans PlanService, targets []Target) ([]byte, error) {
	docs := make([]map[string]any, 0, len(targets))
	for _, t := range targets {
		doc, err := captureTarget(ctx, svc, plans, t)
		if err != nil {
			return nil, fmt.Errorf("icgcompat: capture %s/%s: %w", t.WorkspaceID, t.Env, err)
		}
		docs = append(docs, doc)
	}
	raw, err := json.Marshal(map[string]any{"format": Format, "targets": docs})
	if err != nil {
		return nil, fmt.Errorf("icgcompat: encode capture: %w", err)
	}
	var generic any
	if err := json.Unmarshal(raw, &generic); err != nil {
		return nil, fmt.Errorf("icgcompat: decode capture: %w", err)
	}
	out, err := json.MarshalIndent(mask(generic, ""), "", " ")
	if err != nil {
		return nil, fmt.Errorf("icgcompat: encode masked capture: %w", err)
	}
	return append(out, '\n'), nil
}

func captureTarget(ctx context.Context, svc ICGService, plans PlanService, t Target) (map[string]any, error) {
	ws, env := t.WorkspaceID, t.Env
	doc := map[string]any{"workspace": ws, "env": env}
	doc["gate_before"] = result(svc.GateCheck(ctx, ws, SessionID, env))
	doc["graph_before"] = result(sortedGraph(svc.GraphView(ctx, ws, "", env)))
	doc["compliance"] = result(svc.ComplianceEval(ctx, ws, "", env, ""))
	doc["graph_after"] = result(sortedGraph(svc.GraphView(ctx, ws, "", env)))
	doc["gate_after"] = result(svc.GateCheck(ctx, ws, SessionID, env))
	doc["plan_approval"] = planApproval(ctx, plans, ws, env)
	doc["codegen_preview"] = result(maskCodegenTime(svc.PreviewCodegen(ctx, ws, env, nil)))
	scripts, err := deployScripts(ctx, svc, ws, env)
	if err != nil {
		return nil, err
	}
	doc["deploy_scripts"] = scripts
	return doc, nil
}

// sortedGraph orders the edges by id: the store orders them by created_at, and copied rows can tie.
func sortedGraph(g icg.Graph, err error) (icg.Graph, error) {
	if err != nil {
		return g, err
	}
	sort.SliceStable(g.Edges, func(i, j int) bool { return g.Edges[i].ID < g.Edges[j].ID })
	return g, nil
}

// planApproval drives the probe plan draft to validated to approved and keeps the last status and the refusal text.
func planApproval(ctx context.Context, plans PlanService, ws, env string) map[string]any {
	plan, err := plans.Create(ctx, ws, PlanScope, env, nil, nil, nil)
	if err != nil {
		return map[string]any{"stage": "create", "error": err.Error()}
	}
	for _, to := range []icg.PlanStatus{icg.PlanValidated, icg.PlanApproved} {
		next, err := plans.Move(ctx, ws, SessionID, plan.ID, to)
		if err != nil {
			return map[string]any{"stage": string(to), "status": string(plan.Status), "error": err.Error()}
		}
		plan = next
	}
	return map[string]any{"stage": string(icg.PlanApproved), "status": string(plan.Status)}
}

func deployScripts(ctx context.Context, svc ICGService, ws, env string) (map[string]any, error) {
	out := map[string]any{}
	for _, f := range []icgapp.DeployFormat{icgapp.FormatCloudBuild, icgapp.FormatShell, icgapp.FormatGcloud} {
		res, err := svc.DeployScriptGen(ctx, ws, env, f)
		if err != nil {
			out[string(f)] = outcome{Error: err.Error()}
			continue
		}
		files := map[string]string{}
		for _, p := range res.Files {
			b, err := os.ReadFile(p)
			if err != nil {
				return nil, fmt.Errorf("read deploy script %s: %w", p, err)
			}
			files[filepath.Base(p)] = string(b)
		}
		out[string(f)] = outcome{Value: map[string]any{"result": res, "files": files}}
	}
	return out, nil
}

// mask hides only the values that change from run to run: timestamps, and the random ids of compliance runs.
func mask(v any, parent string) any {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			if isTimeKey(k) || (parent == "Runs" && k == "id") {
				x[k] = masked
				continue
			}
			x[k] = mask(child, k)
		}
		return x
	case []any:
		for i := range x {
			x[i] = mask(x[i], parent)
		}
		return x
	default:
		return v
	}
}

// codegenTime is the clock time in the header line of each generated file.
var codegenTime = regexp.MustCompile(`(# GENERATED by ICG codegen on )\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})`)

// maskCodegenTime hides only the header clock time of the preview files; the rest of the text stays byte-exact.
func maskCodegenTime(files map[string]string, err error) (map[string]string, error) {
	if err != nil {
		return files, err
	}
	for name, body := range files {
		files[name] = codegenTime.ReplaceAllString(body, "${1}"+masked)
	}
	return files, nil
}

func isTimeKey(k string) bool {
	switch k {
	case "created_at", "updated_at", "CreatedAt", "UpdatedAt":
		return true
	}
	return false
}
